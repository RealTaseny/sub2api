-- Run against the pre-255 database after draining requests and batch workers.
-- One consistent snapshot, no writes and no credentials or key values in output.
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;

-- 1. Outstanding frozen balances.
SELECT id AS user_id, frozen_balance
FROM users
WHERE deleted_at IS NULL AND coalesce(frozen_balance, 0) > 0;

-- 2. Jobs that block removal, even when the hold is zero or absent.
SELECT batch_id, user_id, api_key_id, status, hold_amount, estimated_cost, updated_at
FROM batch_image_jobs
WHERE status NOT IN ('completed','failed','cancelled','output_deleted');

-- 3. The ledger, including the archive, is authoritative. Count all holds per
-- user before deciding whether the balance can cover them.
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
), unsettled AS (
    SELECT h.batch_id, h.api_key_id, j.user_id, j.status,
           coalesce(j.hold_amount, j.estimated_cost, 0) AS amount,
           u.frozen_balance, u.deleted_at,
           sum(greatest(coalesce(j.hold_amount, j.estimated_cost, 0), 0))
               OVER (PARTITION BY j.user_id) AS total_held
    FROM open_holds h
    LEFT JOIN batch_image_jobs j USING (batch_id, api_key_id)
    LEFT JOIN users u ON u.id = j.user_id
)
SELECT *, CASE
    WHEN user_id IS NULL THEN 'manual: missing job or mismatched API key'
    WHEN amount <= 0 THEN 'manual: invalid amount'
    WHEN deleted_at IS NOT NULL OR coalesce(frozen_balance, 0) < total_held THEN 'manual: unavailable balance'
    WHEN status IN ('completed','failed','cancelled','output_deleted','created','uploading') THEN 'reconcile'
    ELSE 'drain upstream and settle'
END AS action
FROM unsettled ORDER BY action, user_id, batch_id;

-- 4. Live subscriptions block cleanup. Unused subscription codes and default
-- grants for retired groups will be expired and removed, respectively.
SELECT s.id AS subscription_id, s.user_id, s.group_id, s.expires_at, g.platform
FROM user_subscriptions s JOIN groups g ON g.id = s.group_id
WHERE s.deleted_at IS NULL AND s.status = 'active' AND s.expires_at > now()
  AND g.platform <> 'openai';

SELECT r.id AS redeem_code_id, r.group_id, g.platform
FROM redeem_codes r JOIN groups g ON g.id = r.group_id
WHERE r.type = 'subscription' AND r.status = 'unused' AND g.platform <> 'openai';

WITH gifts AS (
    SELECT s.key, e.entry, e.seq, g.platform
    FROM settings s
    CROSS JOIN LATERAL jsonb_array_elements(
        CASE WHEN (s.key = 'default_subscriptions' OR s.key LIKE 'auth\_source\_default\_%\_subscriptions')
                  AND btrim(s.value) LIKE '[%]' THEN s.value::jsonb ELSE '[]'::jsonb END
    ) WITH ORDINALITY AS e(entry, seq)
    LEFT JOIN groups g ON g.id::text = e.entry->>'group_id'
)
SELECT key, entry->>'group_id' AS group_id, platform FROM gifts WHERE platform <> 'openai';

-- 5. Include orphaned orders. RECENT orders can still receive late callbacks.
SELECT o.id AS order_id, o.status, o.updated_at, o.plan_id, coalesce(o.subscription_group_id, sp.group_id) AS group_id,
       g.platform, CASE WHEN o.status IN ('CANCELLED','EXPIRED') THEN 'RECENT' ELSE 'BLOCK' END AS action
FROM payment_orders o
LEFT JOIN subscription_plans sp ON sp.id = o.plan_id
LEFT JOIN groups g ON g.id = coalesce(o.subscription_group_id, sp.group_id) AND g.deleted_at IS NULL
WHERE o.order_type = 'subscription' AND (g.id IS NULL OR g.platform <> 'openai')
  AND (o.status NOT IN ('COMPLETED','EXPIRED','CANCELLED','REFUNDED','PARTIALLY_REFUNDED')
    OR (o.status IN ('CANCELLED','EXPIRED') AND o.updated_at >= now() - interval '7 days'));

-- 6. Account classes, plans, bound keys and channel monitor inventory.
SELECT CASE
    WHEN platform <> 'openai' OR type <> 'oauth' OR parent_account_id IS NOT NULL
          OR lower(btrim(credentials->>'auth_mode')) IN ('pat','personalaccesstoken','personal_access_token','agentidentity','agent_identity')
          OR lower(btrim(credentials->>'openai_auth_mode')) IN ('pat','personalaccesstoken','personal_access_token','agentidentity','agent_identity') THEN 'retired_legacy_type'
    WHEN status <> 'disabled'
          AND coalesce(btrim(credentials->>'auth_mode'), '') = ''
          AND coalesce(btrim(credentials->>'openai_auth_mode'), '') = ''
          AND coalesce(btrim(credentials->>'ext_agent_host_id'), '') = ''
          AND coalesce(extra->>'siwc_migration_state', '') = '' THEN 'legacy_codex_enrollment_required'
    WHEN coalesce(credentials->>'ext_agent_host_id', '') <> ''
         AND coalesce(credentials->>'client_id', '') <> ''
         AND coalesce(credentials->>'subject', '') <> '' THEN 'enrolled_siwc'
    ELSE 'preserved_disabled_or_other'
END AS account_class, count(*)
FROM accounts WHERE deleted_at IS NULL GROUP BY 1 ORDER BY 1;

SELECT p.id AS plan_id, p.group_id, g.platform
FROM subscription_plans p JOIN groups g ON p.group_id = g.id
WHERE p.for_sale AND g.platform <> 'openai';

SELECT k.id AS api_key_id, k.user_id, k.group_id, g.platform
FROM api_keys k JOIN groups g ON k.group_id = g.id
WHERE k.deleted_at IS NULL AND k.status = 'active' AND g.platform <> 'openai';

SELECT provider, check_mode, count(*) FROM channel_monitors GROUP BY 1, 2 ORDER BY 1, 2;
COMMIT;
