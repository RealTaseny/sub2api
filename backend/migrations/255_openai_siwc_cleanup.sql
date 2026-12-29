-- Offline upgrade. Stop old workers, drain transactions, back up the database
-- and run scripts/preflight_openai_siwc.sql before starting the new server.
-- The migration runner wraps this entire file and its checksum in one transaction.
SET LOCAL lock_timeout = '5s';

-- Preserve the old transaction order: job, billing ledger, then user.
DO $$
BEGIN
    IF to_regclass('public.batch_image_jobs') IS NOT NULL THEN
        LOCK TABLE batch_image_jobs IN ACCESS EXCLUSIVE MODE;
    END IF;
    IF to_regclass('public.batch_image_items') IS NOT NULL THEN
        LOCK TABLE batch_image_items IN ACCESS EXCLUSIVE MODE;
    END IF;
    IF to_regclass('public.batch_image_events') IS NOT NULL THEN
        LOCK TABLE batch_image_events IN ACCESS EXCLUSIVE MODE;
    END IF;
    LOCK TABLE usage_billing_dedup, usage_billing_dedup_archive, users,
               payment_orders, user_subscriptions, subscription_plans,
               redeem_codes, groups, accounts IN SHARE ROW EXCLUSIVE MODE;
END $$;

UPDATE user_subscriptions s
SET status = 'expired', updated_at = now()
FROM groups g
WHERE s.group_id = g.id AND s.deleted_at IS NULL AND s.status = 'active'
  AND s.expires_at <= now() AND g.platform <> 'openai';

DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM users WHERE deleted_at IS NULL AND coalesce(frozen_balance, 0) > 0;
    IF n > 0 THEN
        RAISE EXCEPTION 'Migration 255 aborted: % users have frozen_balance > 0. Run reconcile_batch_image_frozen_balance.sql first.', n;
    END IF;

    IF to_regclass('public.batch_image_jobs') IS NOT NULL THEN
        SELECT count(*) INTO n FROM batch_image_jobs
        WHERE status NOT IN ('completed','failed','cancelled','output_deleted');
        IF n > 0 THEN
            RAISE EXCEPTION 'Migration 255 aborted: % non-terminal batch_image_jobs. Drain or cancel them first.', n;
        END IF;
    END IF;

    -- A missing job row, NULL hold_amount, or archived hold is still a liability.
    WITH ledger AS NOT MATERIALIZED (
        SELECT request_id, api_key_id FROM usage_billing_dedup
        UNION ALL
        SELECT request_id, api_key_id FROM usage_billing_dedup_archive
    ), open_holds AS (
        SELECT DISTINCT substring(h.request_id FROM 18) AS batch_id, h.api_key_id
        FROM ledger h
        WHERE starts_with(h.request_id, 'batch_image_hold:')
          AND NOT EXISTS (
              SELECT FROM ledger t
              WHERE t.api_key_id = h.api_key_id
                AND t.request_id IN ('batch_image_capture:' || substring(h.request_id FROM 18),
                                     'batch_image_release:' || substring(h.request_id FROM 18))
          )
    )
    SELECT count(*) INTO n FROM open_holds;
    IF n > 0 THEN
        RAISE EXCEPTION 'Migration 255 aborted: % open batch_image_hold ledger records. Run reconcile_batch_image_frozen_balance.sql first.', n;
    END IF;

    SELECT count(*) INTO n
    FROM user_subscriptions s JOIN groups g ON g.id = s.group_id
    WHERE s.deleted_at IS NULL AND s.status = 'active' AND s.expires_at > now()
      AND g.platform <> 'openai';
    IF n > 0 THEN
        RAISE EXCEPTION 'Migration 255 aborted: % live non-OpenAI user_subscriptions. Migrate or settle them first.', n;
    END IF;

    SELECT count(*) INTO n
    FROM payment_orders o
    LEFT JOIN subscription_plans sp ON sp.id = o.plan_id
    LEFT JOIN groups g ON g.id = coalesce(o.subscription_group_id, sp.group_id) AND g.deleted_at IS NULL
    WHERE o.order_type = 'subscription'
      AND o.status NOT IN ('COMPLETED','EXPIRED','CANCELLED','REFUNDED','PARTIALLY_REFUNDED')
      AND (g.id IS NULL OR g.platform <> 'openai');
    IF n > 0 THEN
        RAISE EXCEPTION 'Migration 255 aborted: % non-terminal non-OpenAI or orphaned subscription payment_orders. Resolve them first.', n;
    END IF;
END $$;

-- Only reuse the original, unreferenced active seed. Check both historical
-- links without foreign keys and all real foreign keys before dropping tables,
-- including user_allowed_groups, redeem_codes, channel_groups and audit rows.
DO $$
DECLARE
    seed bigint;
    ref record;
    referenced boolean := false;
BEGIN
    SELECT id INTO seed FROM groups g
    WHERE g.deleted_at IS NULL AND g.name = 'default' AND g.platform = 'anthropic'
      AND g.status = 'active' AND (SELECT count(*) FROM groups WHERE deleted_at IS NULL) = 1
      AND NOT EXISTS (SELECT FROM subscription_plans p WHERE p.group_id = g.id)
      AND NOT EXISTS (SELECT FROM payment_orders o WHERE o.subscription_group_id = g.id);

    IF seed IS NOT NULL THEN
        FOR ref IN
            SELECT c.conrelid::regclass AS rel, a.attname
            FROM pg_constraint c
            JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
            WHERE c.contype = 'f' AND c.confrelid = 'groups'::regclass
        LOOP
            EXECUTE format('SELECT EXISTS (SELECT FROM %s WHERE %I = $1)', ref.rel, ref.attname)
                INTO referenced USING seed;
            EXIT WHEN referenced;
        END LOOP;
        IF NOT referenced THEN
            UPDATE groups
            SET name = 'openai-default', description = 'Default OpenAI group',
                platform = 'openai', updated_at = now()
            WHERE id = seed;
        END IF;
    END IF;
END $$;

DROP TABLE IF EXISTS gemini_cached_contents CASCADE;
DROP TABLE IF EXISTS composite_model_routes CASCADE;
DROP TABLE IF EXISTS tls_fingerprint_profiles CASCADE;
DROP TABLE IF EXISTS batch_image_events CASCADE;
DROP TABLE IF EXISTS batch_image_items CASCADE;
DROP TABLE IF EXISTS batch_image_jobs CASCADE;

UPDATE subscription_plans sp
SET for_sale = false, updated_at = now()
FROM groups g
WHERE sp.group_id = g.id AND g.platform <> 'openai' AND sp.for_sale;

UPDATE redeem_codes r
SET status = 'expired'
FROM groups g
WHERE r.group_id = g.id AND r.type = 'subscription' AND r.status = 'unused' AND g.platform <> 'openai';

-- Preserve array order and every entry unrelated to a retired group.
WITH gifts AS (
    SELECT s.key, e.entry, e.seq, g.platform
    FROM settings s
    CROSS JOIN LATERAL jsonb_array_elements(
        CASE WHEN (s.key = 'default_subscriptions' OR s.key LIKE 'auth\_source\_default\_%\_subscriptions')
                  AND btrim(s.value) LIKE '[%]' THEN s.value::jsonb ELSE '[]'::jsonb END
    ) WITH ORDINALITY AS e(entry, seq)
    LEFT JOIN groups g ON g.id::text = e.entry->>'group_id'
), pruned AS (
    SELECT key, coalesce(jsonb_agg(entry ORDER BY seq)
        FILTER (WHERE platform = 'openai' OR platform IS NULL), '[]'::jsonb) AS remaining
    FROM gifts GROUP BY key HAVING bool_or(platform <> 'openai')
)
UPDATE settings s SET value = p.remaining::text, updated_at = now()
FROM pruned p WHERE s.key = p.key;

UPDATE groups
SET status = 'inactive', updated_at = now()
WHERE deleted_at IS NULL AND platform <> 'openai' AND status <> 'inactive';

ALTER TABLE groups ALTER COLUMN platform SET DEFAULT 'openai',
                   ALTER COLUMN supported_model_scopes SET DEFAULT '[]'::jsonb;
UPDATE groups SET supported_model_scopes = '[]'::jsonb, updated_at = now()
WHERE deleted_at IS NULL AND platform = 'openai'
  AND supported_model_scopes = '["claude","gemini_text","gemini_image"]'::jsonb;

-- Never reactivate an administrator-disabled group or collide with an existing name.
DO $$
DECLARE
    candidate text := 'openai-default';
    suffix integer := 0;
BEGIN
    IF NOT EXISTS (SELECT FROM groups WHERE deleted_at IS NULL AND platform = 'openai' AND status = 'active') THEN
        WHILE EXISTS (SELECT FROM groups WHERE deleted_at IS NULL AND name = candidate) LOOP
            suffix := suffix + 1;
            candidate := 'openai-default-' || suffix;
        END LOOP;
        INSERT INTO groups (name, description, platform, status)
        VALUES (candidate, 'Default OpenAI group', 'openai', 'active');
    END IF;
END $$;

-- An unscoped account-statistics card historically applied to every platform.
-- Preserve that scope on the remaining platform and keep retired cards intact.
ALTER TABLE channel_model_pricing ALTER COLUMN platform SET DEFAULT 'openai';
ALTER TABLE channel_account_stats_model_pricing ALTER COLUMN platform SET DEFAULT 'openai';
UPDATE channel_account_stats_model_pricing SET platform = 'openai' WHERE platform = '';

-- Monitor histories and daily rollups reference the monitor ON DELETE CASCADE.
DELETE FROM channel_monitors WHERE provider <> 'openai';
DELETE FROM channel_monitor_request_templates WHERE provider <> 'openai';
UPDATE channel_monitors
SET enabled = enabled AND check_mode <> 'quota' AND btrim(endpoint) <> '' AND btrim(api_key_encrypted) <> '',
    check_mode = 'probe', account_id = NULL, updated_at = now()
WHERE check_mode <> 'probe' OR account_id IS NOT NULL OR (enabled AND (btrim(endpoint) = '' OR btrim(api_key_encrypted) = ''));

ALTER TABLE channel_monitors DROP CONSTRAINT IF EXISTS channel_monitors_provider_check;
ALTER TABLE channel_monitors ADD CONSTRAINT channel_monitors_provider_check CHECK (provider = 'openai');
ALTER TABLE channel_monitor_request_templates DROP CONSTRAINT IF EXISTS channel_monitor_request_templates_provider_check;
ALTER TABLE channel_monitor_request_templates ADD CONSTRAINT channel_monitor_request_templates_provider_check CHECK (provider = 'openai');
ALTER TABLE channel_monitors DROP CONSTRAINT IF EXISTS channel_monitors_check_mode_check;
ALTER TABLE channel_monitors ADD CONSTRAINT channel_monitors_check_mode_check CHECK (check_mode = 'probe');

-- Preserve operators' choices for passive monitoring. Do not enable OpenAI
-- when the installation had configured only retired platforms.
ALTER TABLE channel_monitor_v2_config ALTER COLUMN platforms SET DEFAULT '[]'::jsonb;
UPDATE channel_monitor_v2_config c
SET platforms = COALESCE((
        SELECT jsonb_agg(p ORDER BY ordinal)
        FROM jsonb_array_elements(c.platforms) WITH ORDINALITY AS e(p, ordinal)
        WHERE p->>'platform' = 'openai'
    ), '[]'::jsonb),
    version = version + 1, updated_at = now()
WHERE EXISTS (
    SELECT 1 FROM jsonb_array_elements(c.platforms) p
    WHERE p->>'platform' IS DISTINCT FROM 'openai'
);

-- Retire other account types, shadow accounts and both legacy authentication keys.
UPDATE accounts
SET status = 'disabled', schedulable = false,
    error_message = 'Account platform/type/auth_mode retired in OpenAI SIWC-only edition',
    extra = coalesce(extra, '{}') || '{"siwc_migration_state":"retired_legacy_type"}'::jsonb,
    updated_at = now()
WHERE deleted_at IS NULL
  AND coalesce(extra->>'siwc_migration_state', '') <> 'retired_legacy_type'
  AND (platform <> 'openai' OR type <> 'oauth' OR parent_account_id IS NOT NULL
          OR lower(btrim(credentials->>'auth_mode')) IN ('pat','personalaccesstoken','personal_access_token','agentidentity','agent_identity')
          OR lower(btrim(credentials->>'openai_auth_mode')) IN ('pat','personalaccesstoken','personal_access_token','agentidentity','agent_identity'));

-- Enrolled SIWC accounts and already disabled OAuth accounts are unchanged.
-- Preserve an explicit admin_paused flag even when schedulable disagrees.
UPDATE accounts
SET status = 'error', schedulable = false,
    error_message = 'Legacy Codex OAuth token requires first-time Sign in with ChatGPT (SIWC) enrollment',
    credentials = coalesce(credentials, '{}') || '{"siwc_state":"reauth_required"}'::jsonb,
    extra = jsonb_build_object('admin_paused', NOT schedulable)
            || coalesce(extra, '{}') || '{"siwc_migration_state":"legacy_codex_enrollment_required"}'::jsonb,
    updated_at = now()
WHERE deleted_at IS NULL AND platform = 'openai' AND type = 'oauth' AND parent_account_id IS NULL
  AND status <> 'disabled'
  AND coalesce(btrim(credentials->>'auth_mode'), '') = ''
  AND coalesce(btrim(credentials->>'openai_auth_mode'), '') = ''
  AND coalesce(btrim(credentials->>'ext_agent_host_id'), '') = ''
  AND coalesce(extra->>'siwc_migration_state', '') = '';
