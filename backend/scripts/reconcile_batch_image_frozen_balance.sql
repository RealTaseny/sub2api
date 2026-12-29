-- Offline only, after a full backup. Run preflight_openai_siwc.sql first.
-- The same lock order as the old hold transaction and migration 255 prevents
-- a ledger/body race. Any discrepancy rolls back the entire reconciliation.
BEGIN;
SET LOCAL lock_timeout = '5s';
LOCK TABLE batch_image_jobs IN ACCESS EXCLUSIVE MODE;
LOCK TABLE usage_billing_dedup, usage_billing_dedup_archive, users IN SHARE ROW EXCLUSIVE MODE;

CREATE TEMP VIEW open_batch_image_holds AS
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
SELECT h.batch_id, h.api_key_id, j.user_id, j.request_hash, j.status,
       coalesce(j.hold_amount, j.estimated_cost, 0) AS amount
FROM open_holds h LEFT JOIN batch_image_jobs j USING (batch_id, api_key_id);

DO $$
DECLARE
    j record;
    v_fp text;
    v_ins bigint;
    v_upd bigint;
BEGIN
    IF EXISTS (SELECT FROM batch_image_jobs WHERE status IN ('submitted','running')) THEN
        RAISE EXCEPTION 'Drain submitted/running batch jobs before reconciling';
    END IF;

    SELECT * INTO j FROM open_batch_image_holds
    WHERE user_id IS NULL OR amount <= 0
       OR status NOT IN ('completed','failed','cancelled','output_deleted','created','uploading')
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'Manual reconciliation required for batch % (key %, user %, status %, amount %). See preflight_openai_siwc.sql.',
            j.batch_id, j.api_key_id, j.user_id, j.status, j.amount;
    END IF;

    FOR j IN SELECT * FROM open_batch_image_holds ORDER BY user_id, batch_id LOOP
        -- Same bytes as the legacy Go hold command with ActualAmount = 0.
        v_fp := encode(sha256(convert_to(format('%s|%s|%s|%s|0.0000000000%s',
            j.user_id, j.api_key_id, btrim(j.batch_id), to_char(j.amount, 'FM9999999990.0000000000'),
            CASE WHEN btrim(coalesce(j.request_hash, '')) <> '' THEN '|' || btrim(j.request_hash) ELSE '' END
        ), 'UTF8')), 'hex');

        INSERT INTO usage_billing_dedup(request_id, api_key_id, request_fingerprint)
        VALUES ('batch_image_release:' || j.batch_id, j.api_key_id, v_fp)
        ON CONFLICT (request_id, api_key_id) DO NOTHING;
        GET DIAGNOSTICS v_ins = ROW_COUNT;
        IF v_ins = 1 THEN
            UPDATE users
            SET balance = balance + j.amount, frozen_balance = frozen_balance - j.amount, updated_at = now()
            WHERE id = j.user_id AND deleted_at IS NULL AND coalesce(frozen_balance, 0) >= j.amount;
            GET DIAGNOSTICS v_upd = ROW_COUNT;
            IF v_upd <> 1 THEN
                RAISE EXCEPTION 'Balance refund mismatch for batch % (user %, amount %)', j.batch_id, j.user_id, j.amount;
            END IF;

            UPDATE batch_image_jobs
            SET status = CASE WHEN status IN ('created','uploading') THEN 'cancelled' ELSE status END,
                finished_at = coalesce(finished_at, now()), settled_at = coalesce(settled_at, now()), updated_at = now()
            WHERE batch_id = j.batch_id AND api_key_id = j.api_key_id;
        END IF;
    END LOOP;

    IF EXISTS (SELECT FROM users WHERE coalesce(frozen_balance, 0) <> 0)
       OR EXISTS (SELECT FROM open_batch_image_holds) THEN
        RAISE EXCEPTION 'Unmatched frozen balances or open holds remain. See preflight_openai_siwc.sql.';
    END IF;
END $$;
DROP VIEW pg_temp.open_batch_image_holds;
COMMIT;
