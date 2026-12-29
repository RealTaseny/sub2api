package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/setting"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// SIWCReadyVersion checks just the durable authorization state. A stale
// scheduler snapshot plus a late cache write must not resurrect revoked tokens.
func (r *accountRepository) SIWCReadyVersion(ctx context.Context, id int64) (int64, error) {
	rows, err := r.sql.QueryContext(ctx, `
		SELECT (credentials->>'_token_version')::bigint FROM accounts
		WHERE id = $1 AND deleted_at IS NULL AND status = 'active'
			AND platform = 'openai' AND type = 'oauth' AND parent_account_id IS NULL
			AND credentials->>'siwc_state' = 'ready'
			AND error_message IS DISTINCT FROM 'chatgpt_client_rejected'
			AND extra->>'siwc_migration_state' IS DISTINCT FROM 'retired_legacy_type'
			AND btrim(credentials->>'client_id') <> ''
			AND btrim(credentials->>'subject') <> ''
			AND btrim(credentials->>'ext_agent_host_id') <> ''
			AND credentials->>'scope' ~ '(^|[[:space:]])chatgpt[.]tokens[.]use[.]direct([[:space:]]|$)'
	`, id)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var version int64
	if err := rows.Scan(&version); err != nil {
		return 0, err
	}
	return version, rows.Err()
}

// Concurrent first sign-ins across multiple instances must agree on the
// installation ID. The winner's value is read after INSERT ON CONFLICT.
func (r *settingRepository) EnsureSIWCHostID(ctx context.Context, proposed string) (string, error) {
	const key = service.SettingKeyOpenAISIWCHostID
	err := r.client.Setting.Create().SetKey(key).SetValue(proposed).SetUpdatedAt(time.Now()).
		OnConflictColumns(setting.FieldKey).DoNothing().Exec(ctx)
	// PostgreSQL returns no row for DO NOTHING RETURNING id when another
	// instance has already created the setting. Read the winning value below.
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	return r.GetValue(ctx, key)
}
