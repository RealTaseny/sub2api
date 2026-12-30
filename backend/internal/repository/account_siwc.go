package repository

import (
	"context"
	"encoding/json"
	"errors"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func siwcReadyPredicate(s *entsql.Selector) {
	s.Where(entsql.And(
		entsql.EQ(s.C(dbaccount.FieldPlatform), service.PlatformOpenAI),
		entsql.EQ(s.C(dbaccount.FieldType), service.AccountTypeOAuth),
		entsql.IsNull(s.C(dbaccount.FieldParentAccountID)),
		entsql.Or(
			sqljson.ValueEQ(s.C(dbaccount.FieldCredentials), "ready", sqljson.Path("siwc_state")),
			entsql.And(
				sqljson.ValueEQ(s.C(dbaccount.FieldCredentials), "codex_only", sqljson.Path("siwc_state")),
				sqljson.ValueEQ(s.C(dbaccount.FieldCredentials), "ready", sqljson.Path("codex_state")),
			),
		),
		entsql.ExprP("COALESCE("+s.C(dbaccount.FieldExtra)+"->>'admin_paused','false') <> 'true'"),
	))
}

func (r *accountRepository) ListPendingSIWCVerificationAccounts(ctx context.Context) ([]service.Account, error) {
	rows, err := r.client.Account.Query().Where(
		dbaccount.DeletedAtIsNil(), dbaccount.PlatformEQ(service.PlatformOpenAI),
		dbaccount.TypeEQ(service.AccountTypeOAuth), dbaccount.StatusNEQ(service.StatusDisabled),
		dbaccount.ParentAccountIDIsNil(),
		dbaccount.Or(dbaccount.ErrorMessageIsNil(), dbaccount.ErrorMessageNEQ("chatgpt_client_rejected")),
		func(s *entsql.Selector) {
			s.Where(sqljson.ValueEQ(s.C(dbaccount.FieldCredentials), "verifying", sqljson.Path("siwc_state")))
		},
	).Order(dbaccount.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	return r.accountsToService(ctx, rows)
}

// ApplyOpenAISIWCCredentials replaces only the registration and tokens. A mapping
// or pause edited while the issuer was responding belongs to the locked row.
func (r *accountRepository) ApplyOpenAISIWCCredentials(ctx context.Context, id, expectedTokenVersion int64, credentials, extraPatch map[string]any) (bool, error) {
	creds, err := json.Marshal(credentials)
	if err != nil {
		return false, err
	}
	patch, err := json.Marshal(normalizeJSONMap(extraPatch))
	if err != nil {
		return false, err
	}
	return r.applySIWCChange(ctx, id, `
        WITH changed AS (
            UPDATE accounts a
            SET credentials=($3::jsonb - 'model_mapping') ||
                    CASE WHEN a.credentials ? 'model_mapping' THEN jsonb_build_object('model_mapping',a.credentials->'model_mapping') ELSE '{}'::jsonb END,
                extra=COALESCE(a.extra,'{}'::jsonb) || ($4::jsonb - 'admin_paused'),
                status=CASE WHEN $3::jsonb->>'siwc_state'='ready' THEN 'active' ELSE 'error' END,
                schedulable=($3::jsonb->>'siwc_state'='ready' AND COALESCE(a.extra->>'admin_paused','false') <> 'true'),
                error_message=CASE WHEN $3::jsonb->>'siwc_state'='ready' THEN '' ELSE $3::jsonb->>'siwc_state' END,
                updated_at=NOW()
            WHERE a.id=$1 AND deleted_at IS NULL AND a.parent_account_id IS NULL
                AND a.platform='openai' AND a.type='oauth' AND a.status<>'disabled'
                AND (a.extra->>'siwc_migration_state') IS DISTINCT FROM 'retired_legacy_type'
                AND COALESCE((a.credentials->>'_token_version')::bigint,0)=$2
                AND ($3::jsonb->>'_token_version')::bigint=$2+1
                AND $3::jsonb->>'siwc_state' IN ('verifying','consent_required','reauth_required','ready')
            RETURNING id
        ) INSERT INTO scheduler_outbox (event_type,account_id) SELECT $5,id FROM changed`,
		id, expectedTokenVersion, string(creds), string(patch), service.SchedulerOutboxEventAccountChanged)
}

// UpdateOpenAIOAuthTerminalErrorIfCredentialsUnchanged quarantines the exact
// token generation rejected by the issuer, never a later reauthorization.
func (r *accountRepository) UpdateOpenAIOAuthTerminalErrorIfCredentialsUnchanged(ctx context.Context, id int64, expectedCreds map[string]any, expectedProxyID *int64, sanitizedCreds map[string]any, errorMsg string) (bool, error) {
	expected, err := json.Marshal(expectedCreds)
	if err != nil {
		return false, err
	}
	sanitized, err := json.Marshal(normalizeJSONMap(sanitizedCreds))
	if err != nil {
		return false, err
	}
	return r.applySIWCChange(ctx, id, `
        WITH changed AS (
            UPDATE accounts SET credentials=($4::jsonb - ARRAY['access_token','refresh_token','id_token','scope','expires_at','earliest_refresh_at','verifying_since','model_mapping'])
                    || jsonb_build_object('siwc_state','reauth_required','_token_version',COALESCE((credentials->>'_token_version')::bigint,0)+1)
                    || CASE WHEN credentials ? 'model_mapping' THEN jsonb_build_object('model_mapping',credentials->'model_mapping') ELSE '{}'::jsonb END,
                status='error',schedulable=FALSE,error_message=$5,updated_at=NOW()
            WHERE id=$1 AND (credentials-'model_mapping')=($2::jsonb-'model_mapping') AND proxy_id IS NOT DISTINCT FROM $3
                AND deleted_at IS NULL AND parent_account_id IS NULL AND platform='openai' AND type='oauth' AND status<>'disabled'
            RETURNING id
        ) INSERT INTO scheduler_outbox (event_type,account_id) SELECT $6,id FROM changed`,
		id, string(expected), expectedProxyID, string(sanitized), errorMsg, service.SchedulerOutboxEventAccountChanged)
}

func (r *accountRepository) applySIWCChange(ctx context.Context, id int64, query string, args ...any) (bool, error) {
	if r == nil || r.sql == nil {
		return false, errors.New("missing SIWC database connection")
	}
	res, err := r.sql.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	r.syncSchedulerAccountSnapshotDetached(ctx, id)
	return true, nil
}

// UpdateCodexBinding never changes SIWC credentials, scheduling or account errors.
// The two generations guard against both a concurrent primary reauth and a late
// Codex refresh overwriting an unlink. Only the safe state enters the scheduler.
func (r *accountRepository) UpdateCodexBinding(ctx context.Context, a *service.Account, patch map[string]any, clearPlan bool) (bool, error) {
	raw, err := json.Marshal(patch)
	if err != nil {
		return false, err
	}
	return r.applySIWCChange(ctx, a.ID, `
        WITH changed AS (
            UPDATE accounts SET credentials=(credentials - ARRAY['codex_oauth','codex_state']) || $4::jsonb ||
                jsonb_build_object('codex_version',$3::bigint+1),
                schedulable=CASE WHEN credentials->>'siwc_state'='codex_only' AND COALESCE($4::jsonb->>'codex_state','')<>'ready' THEN FALSE ELSE schedulable END,
                extra=CASE WHEN $5 THEN extra - 'codex_plan' ELSE extra END,updated_at=NOW()
            WHERE id=$1 AND deleted_at IS NULL AND platform='openai' AND type='oauth'
                AND COALESCE((credentials->>'_token_version')::bigint,0)=$2
                AND COALESCE((credentials->>'codex_version')::bigint,0)=$3
                AND proxy_id IS NOT DISTINCT FROM $7
            RETURNING id
        ) INSERT INTO scheduler_outbox (event_type,account_id) SELECT $6,id FROM changed`,
		a.ID, a.GetCredentialAsInt64("_token_version"), a.GetCredentialAsInt64("codex_version"), string(raw), clearPlan, service.SchedulerOutboxEventAccountChanged, a.ProxyID)
}

func (r *accountRepository) SaveCodexPlan(ctx context.Context, id, version int64, plan map[string]any) (bool, error) {
	raw, err := json.Marshal(plan)
	if err != nil {
		return false, err
	}
	res, err := r.sql.ExecContext(ctx, `UPDATE accounts SET extra=jsonb_set(COALESCE(extra,'{}'::jsonb),'{codex_plan}',$3::jsonb),updated_at=NOW()
        WHERE id=$1 AND deleted_at IS NULL AND credentials->>'codex_state'='ready'
        AND (credentials->>'codex_version')::bigint=$2`, id, version, string(raw))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
