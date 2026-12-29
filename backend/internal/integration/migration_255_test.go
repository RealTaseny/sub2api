//go:build integration

package integration

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// PostgreSQL executes each historical _notx.sql statement outside a transaction.
// Keep 255 out of the template so every scenario starts with the real old schema.
func pre255Database(t *testing.T) *tcpostgres.PostgresContainer {
	t.Helper()
	files, err := fs.Glob(migrations.FS, "*.sql")
	require.NoError(t, err)
	var init strings.Builder
	_, _ = init.WriteString(`CREATE TABLE schema_migrations (
        filename text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now()
    );
`)
	count := 0
	for _, file := range files {
		if file >= "255" {
			break
		}
		content, err := migrations.FS.ReadFile(file)
		require.NoError(t, err)
		body := strings.TrimSpace(string(content))
		tx := !strings.HasSuffix(file, "_notx.sql")
		if tx {
			_, _ = init.WriteString("BEGIN;\n")
		}
		fmt.Fprintf(&init, "%s\nINSERT INTO schema_migrations(filename, checksum) VALUES ('%s','%x');\n",
			body, file, sha256.Sum256([]byte(body)))
		if tx {
			_, _ = init.WriteString("COMMIT;\n")
		}
		count++
	}
	require.Equal(t, 308, count)
	history := filepath.Join(t.TempDir(), "history.sql")
	require.NoError(t, os.WriteFile(history, []byte(init.String()), 0600))
	pg, err := tcpostgres.Run(t.Context(), "postgres:16-alpine",
		tcpostgres.WithDatabase("ledger"), tcpostgres.WithInitScripts(history), tcpostgres.BasicWaitStrategies())
	if pg != nil {
		t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	}
	require.NoError(t, err)
	require.NoError(t, pg.Snapshot(t.Context()))
	return pg
}

func TestMigration255(t *testing.T) {
	pg := pre255Database(t)
	dsn, err := pg.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)

	fresh := func(t *testing.T) *sql.DB {
		t.Helper()
		require.NoError(t, pg.Restore(t.Context()))
		db, err := sql.Open("postgres", dsn)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, db.Close()) })
		return db
	}
	exec := func(t *testing.T, db *sql.DB, sqlText string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), sqlText, args...)
		require.NoError(t, err)
	}
	check := func(t *testing.T, db *sql.DB, statement string) {
		t.Helper()
		var ok bool
		require.NoError(t, db.QueryRowContext(t.Context(), statement).Scan(&ok))
		require.True(t, ok, statement)
	}

	migration, err := migrations.FS.ReadFile("255_openai_siwc_cleanup.sql")
	require.NoError(t, err)
	cleanup := string(migration)
	preflight, err := os.ReadFile("../../scripts/preflight_openai_siwc.sql")
	require.NoError(t, err)
	reconciliation, err := os.ReadFile("../../scripts/reconcile_batch_image_frozen_balance.sql")
	require.NoError(t, err)
	reconcile := string(reconciliation)
	blocked := func(t *testing.T, db *sql.DB, statement, reason string) {
		t.Helper()
		conn, err := db.Conn(t.Context())
		require.NoError(t, err)
		defer func() { _ = conn.Close() }()
		_, err = conn.ExecContext(t.Context(), statement)
		require.ErrorContains(t, err, reason)
		// The reconciliation file contains an explicit transaction.
		if statement == reconcile {
			_, err = conn.ExecContext(t.Context(), "ROLLBACK")
			require.NoError(t, err)
		}
		check(t, db, "SELECT to_regclass('batch_image_jobs') IS NOT NULL")
	}
	const user = `INSERT INTO users(id,email,password_hash) VALUES (42,'test@example.invalid','hash');`
	const seedHold = `INSERT INTO batch_image_jobs
        (batch_id, user_id, api_key_id, provider, model, status, item_count, estimated_cost, hold_amount, request_hash)
        VALUES ('restore',42,7,'old','old','failed',1,2.375,NULL,' payload ');
        INSERT INTO usage_billing_dedup_archive(request_id,api_key_id,request_fingerprint,created_at)
        VALUES ('batch_image_hold:restore',7,'legacy',now());`

	t.Run("fresh install and pg_dump rollback", func(t *testing.T) {
		db := fresh(t)
		exec(t, db, string(preflight))
		check(t, db, "SELECT count(*)=308 FROM schema_migrations")
		run := func(args ...string) {
			t.Helper()
			code, reader, err := pg.Exec(t.Context(), args)
			require.NoError(t, err)
			out, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.Zerof(t, code, "%s", out)
		}
		run("pg_dump", "-U", "postgres", "-Fc", "-d", "ledger", "-f", "/tmp/before.dump")
		exec(t, db, cleanup)
		check(t, db, `SELECT id=1 AND name='openai-default' AND platform='openai' AND status='active'
                         AND supported_model_scopes='[]' FROM groups`)
		check(t, db, `SELECT to_regclass('batch_image_jobs') IS NULL AND to_regclass('batch_image_items') IS NULL
          AND to_regclass('batch_image_events') IS NULL AND to_regclass('gemini_cached_contents') IS NULL
          AND to_regclass('composite_model_routes') IS NULL AND to_regclass('tls_fingerprint_profiles') IS NULL`)
		verifyFirstSIWCRequest(t, db)
		exec(t, db, "CREATE DATABASE restored")
		run("pg_restore", "-U", "postgres", "--exit-on-error", "-d", "restored", "/tmp/before.dump")
		restored, err := sql.Open("postgres", strings.Replace(dsn, "/ledger?", "/restored?", 1))
		require.NoError(t, err)
		defer func() { _ = restored.Close() }()
		check(t, restored, `SELECT name='default' AND platform='anthropic'
            AND to_regclass('batch_image_jobs') IS NOT NULL FROM groups WHERE id=1`)
	})

	for name, setup := range map[string]string{
		"inactive default":       "UPDATE groups SET status='inactive'",
		"reserved inactive name": "INSERT INTO groups(name,platform,status) VALUES('openai-default','openai','inactive')",
		"reserved numeric suffixes": `INSERT INTO groups(name,platform,status) VALUES
			('openai-default','other','active'),
			('openai-default-1','openai','inactive'),
			('openai-default-2','other','inactive')`,
		"reserved retired name": "INSERT INTO groups(name,platform) VALUES('openai-default','other')",
		"user grant":            user + "INSERT INTO user_allowed_groups(user_id,group_id) VALUES (42,1)",
		"redeem code":           "INSERT INTO redeem_codes(code,type,value,group_id) VALUES ('example','subscription',1,1)",
		"channel":               "INSERT INTO channels(id,name) VALUES (42,'test'); INSERT INTO channel_groups(channel_id,group_id) VALUES(42,1)",
	} {
		t.Run(name, func(t *testing.T) {
			db := fresh(t)
			exec(t, db, setup)
			exec(t, db, cleanup)
			check(t, db, "SELECT name='default' AND status='inactive' AND platform='anthropic' FROM groups WHERE id=1")
			check(t, db, `SELECT count(*)=1 FROM groups WHERE name LIKE 'openai-default%'
                AND platform='openai' AND status='active' AND id<>1`)
			verifyFirstSIWCRequest(t, db)
			if strings.HasPrefix(name, "reserved") {
				check(t, db, "SELECT status='inactive' FROM groups WHERE name='openai-default'")
				candidate := "openai-default-1"
				if name == "reserved numeric suffixes" {
					candidate = "openai-default-3"
					check(t, db, `SELECT count(*)=2 AND bool_and(status='inactive') FROM groups
						WHERE name IN ('openai-default-1','openai-default-2')`)
				}
				var assigned string
				require.NoError(t, db.QueryRowContext(t.Context(), `SELECT g.name FROM account_groups ag JOIN groups g ON g.id=ag.group_id
					JOIN accounts a ON a.id=ag.account_id WHERE a.name='first'`).Scan(&assigned))
				require.Equal(t, candidate, assigned)
			}
		})
	}

	t.Run("archived hold, rollback on short balance, byte exact release and replay", func(t *testing.T) {
		db := fresh(t)
		exec(t, db, user+seedHold+`
            UPDATE users SET balance=10, frozen_balance=2.38;
            INSERT INTO batch_image_jobs(batch_id,user_id,api_key_id,provider,model,status,item_count,hold_amount)
            VALUES ('a-first',42,7,'old','old','created',1,0.25);
            INSERT INTO usage_billing_dedup(request_id,api_key_id,request_fingerprint)
            VALUES ('batch_image_hold:a-first',7,'legacy'),('batch_image_release:restore',8,'different-key');`)
		exec(t, db, string(preflight))
		blocked(t, db, cleanup, "frozen_balance")
		blocked(t, db, reconcile, "Balance refund mismatch")
		check(t, db, "SELECT count(*)=0 FROM usage_billing_dedup WHERE api_key_id=7 AND starts_with(request_id,'batch_image_release:')")
		check(t, db, "SELECT balance=10 AND frozen_balance=2.38 FROM users WHERE id=42")
		exec(t, db, "UPDATE users SET frozen_balance=2.625")
		exec(t, db, reconcile)
		exec(t, db, reconcile)
		check(t, db, "SELECT balance=12.625 AND frozen_balance=0 FROM users WHERE id=42")
		check(t, db, "SELECT count(*)=2 FROM batch_image_jobs WHERE settled_at IS NOT NULL AND finished_at IS NOT NULL AND status IN ('failed','cancelled')")
		for batch, raw := range map[string]string{
			"restore": fmt.Sprintf("%d|%d|%s|%0.10f|%0.10f|%s", 42, 7, "restore", 2.375, 0.0, "payload"),
			"a-first": fmt.Sprintf("%d|%d|%s|%0.10f|%0.10f", 42, 7, "a-first", 0.25, 0.0),
		} {
			var actual string
			require.NoError(t, db.QueryRow("SELECT request_fingerprint FROM usage_billing_dedup WHERE api_key_id=7 AND request_id=$1", "batch_image_release:"+batch).Scan(&actual))
			require.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte(raw))), actual)
		}
		exec(t, db, cleanup)
	})

	for name, statement := range map[string]string{
		"orphan":         "DELETE FROM batch_image_jobs",
		"mismatched key": "UPDATE batch_image_jobs SET api_key_id=8",
		"zero amount":    "UPDATE batch_image_jobs SET hold_amount=0",
		"missing amount": "UPDATE batch_image_jobs SET estimated_cost=0",
	} {
		t.Run(name, func(t *testing.T) {
			db := fresh(t)
			exec(t, db, user+seedHold+statement)
			exec(t, db, string(preflight))
			blocked(t, db, cleanup, "open batch_image_hold")
			blocked(t, db, reconcile, "Manual reconciliation required")
			check(t, db, "SELECT count(*)=0 FROM usage_billing_dedup")
		})
	}
	t.Run("terminal jobs with released or captured funds or no hold", func(t *testing.T) {
		db := fresh(t)
		exec(t, db, user+seedHold+`
          INSERT INTO usage_billing_dedup(request_id,api_key_id,request_fingerprint) VALUES
            ('batch_image_release:restore',7,'released'), ('batch_image_hold:captured',7,'legacy');
          INSERT INTO usage_billing_dedup_archive(request_id,api_key_id,request_fingerprint,created_at)
            VALUES ('batch_image_capture:captured',7,'captured',now());
          INSERT INTO batch_image_jobs(batch_id,user_id,api_key_id,provider,model,status,item_count,hold_amount)
            VALUES ('never-frozen',42,7,'old','old','failed',1,10);`)
		exec(t, db, reconcile)
		check(t, db, "SELECT count(*)=2 FROM usage_billing_dedup")
		exec(t, db, cleanup)
	})

	t.Run("zero amount upstream work", func(t *testing.T) {
		db := fresh(t)
		exec(t, db, `INSERT INTO batch_image_jobs(batch_id,user_id,api_key_id,provider,model,status,item_count,hold_amount)
               VALUES ('running',42,7,'old','old','running',1,0)`)
		blocked(t, db, cleanup, "non-terminal batch_image_jobs")
		blocked(t, db, reconcile, "Drain submitted/running")
	})
	t.Run("active subscription blocks but expired and soft deleted subscriptions do not", func(t *testing.T) {
		db := fresh(t)
		exec(t, db, user+`
          INSERT INTO user_subscriptions(group_id,user_id,starts_at,expires_at,deleted_at)
          VALUES (1,42,now(),now()+interval '1 day',now()), (1,42,now(),now()+interval '1 day',NULL);`)
		blocked(t, db, cleanup, "live non-OpenAI")
		exec(t, db, "UPDATE user_subscriptions SET expires_at=now() WHERE deleted_at IS NULL")
		exec(t, db, cleanup)
		check(t, db, "SELECT status='expired' FROM user_subscriptions WHERE deleted_at IS NULL")
		check(t, db, "SELECT status='active' FROM user_subscriptions WHERE deleted_at IS NOT NULL")
	})
	t.Run("all payment states, missing or soft-deleted groups, plan-only order", func(t *testing.T) {
		db := fresh(t)
		exec(t, db, `INSERT INTO payment_orders(user_id,amount,pay_amount,expires_at,order_type,subscription_group_id)
          VALUES (42,9.99,73.22,now(),'subscription',1)`)
		for _, status := range []string{"PENDING", "PAID", "RECHARGING", "FAILED", "REFUND_REQUESTED", "REFUNDING", "REFUND_PENDING", "REFUND_FAILED"} {
			exec(t, db, "UPDATE payment_orders SET status=$1", status)
			blocked(t, db, cleanup, "subscription payment_orders")
		}
		exec(t, db, "UPDATE payment_orders SET status='PAID',subscription_group_id=NULL")
		blocked(t, db, cleanup, "orphaned")
		exec(t, db, `INSERT INTO subscription_plans(id,group_id,name,price) VALUES (98,1,'test',9.99);
                     UPDATE payment_orders SET plan_id=98`)
		blocked(t, db, cleanup, "subscription payment_orders")
		exec(t, db, `UPDATE groups SET deleted_at=now(),platform='openai'`)
		blocked(t, db, cleanup, "orphaned")
		exec(t, db, `UPDATE groups SET deleted_at=NULL,platform='anthropic'; DELETE FROM payment_orders;
            INSERT INTO payment_orders(user_id,amount,pay_amount,expires_at,order_type,subscription_group_id,status)
            SELECT 42,9.99,73.22,now(),'subscription',1,status FROM
            unnest(ARRAY['COMPLETED','EXPIRED','CANCELLED','REFUNDED','PARTIALLY_REFUNDED']) AS status`)
		exec(t, db, string(preflight))
		exec(t, db, cleanup)
		check(t, db, "SELECT NOT for_sale FROM subscription_plans WHERE id=98")
	})

	t.Run("account classes, gifts, monitors and zero writes on second run", func(t *testing.T) {
		db := fresh(t)
		exec(t, db, `INSERT INTO groups(id,name,platform) VALUES (55,'live','openai');
          INSERT INTO redeem_codes(code,type,value,group_id) VALUES ('example','subscription',1,1);
          INSERT INTO settings(key,value) VALUES ('default_subscriptions','[{"group_id":1},{"group_id":55}]')
          ON CONFLICT(key) DO UPDATE SET value=excluded.value;
          UPDATE settings SET value='[{"group_id":1}]' WHERE key='auth_source_default_email_subscriptions';
          INSERT INTO accounts(id,name,platform,type,status,schedulable,credentials,extra)
          VALUES (1,'old','openai','oauth','active',false,'{}','{}'),
                 (2,'paused','openai','oauth','active',true,'{}','{"admin_paused":true}'),
                 (3,'disabled','openai','oauth','disabled',false,'{}','{}'),
                 (4,'registered','openai','oauth','active',true,'{"client_id":"id","subject":"sub","ext_agent_host_id":"h","siwc_state":"ready"}','{}'),
                 (5,'other','other','oauth','active',true,'{}','{}'),
                 (6,'key','openai','apikey','active',true,'{}','{}'),
                 (7,'personal','openai','oauth','active',true,'{"openai_auth_mode":"personalAccessToken"}','{}'),
                 (8,'agent','openai','oauth','active',true,'{"auth_mode":"AgentIdentity"}','{}');
          CREATE TEMP TABLE unmodified AS SELECT * FROM accounts WHERE id IN (3,4);
          INSERT INTO accounts(id,name,platform,type,parent_account_id,quota_dimension) VALUES (9,'shadow','openai','oauth',4,'spark');
          INSERT INTO channel_monitors(id,name,provider,endpoint,api_key_encrypted,primary_model,interval_seconds,created_by,check_mode)
          VALUES (1,'old','gemini','e','k','m',30,1,'probe'),(2,'quota','openai','','','m',30,1,'quota'),
                 (3,'both','openai','e','k','m',30,1,'quota_probe'),(4,'empty','openai','','k','m',30,1,'quota_probe');
          UPDATE channel_monitors SET account_id = 4 WHERE id IN (2,3);
          UPDATE channel_monitor_v2_config SET platforms='[{"platform":"retired","enabled":true},{"platform":"openai","enabled":false,"models":["gpt-5.4"]}]';
          INSERT INTO channel_monitor_histories(monitor_id,model,status) VALUES(1,'m','operational');
          INSERT INTO channel_monitor_daily_rollups(monitor_id,model,bucket_date) VALUES (1,'m',current_date);`)
		exec(t, db, string(preflight))
		exec(t, db, cleanup)
		check(t, db, `SELECT count(*)=2 FROM accounts WHERE id IN (1,2) AND NOT schedulable AND status='error'
            AND credentials->>'siwc_state'='reauth_required' AND extra->>'admin_paused'='true'`)
		check(t, db, `SELECT NOT EXISTS (SELECT * FROM unmodified EXCEPT SELECT * FROM accounts WHERE id IN (3,4))`)
		check(t, db, `SELECT status='active' AND schedulable AND credentials->>'siwc_state'='ready' FROM accounts WHERE id=4`)
		check(t, db, `SELECT count(*)=5 FROM accounts WHERE id>=5 AND status='disabled' AND NOT schedulable AND extra->>'siwc_migration_state'='retired_legacy_type'`)
		check(t, db, `SELECT status='expired' FROM redeem_codes WHERE code='example'`)
		check(t, db, `SELECT value::jsonb='[{"group_id":55}]' FROM settings WHERE key='default_subscriptions'`)
		check(t, db, `SELECT value::jsonb='[]' FROM settings WHERE key='auth_source_default_email_subscriptions'`)
		check(t, db, `SELECT count(*)=3 AND bool_and(check_mode='probe' AND provider='openai' AND account_id IS NULL AND enabled=(id=3)) FROM channel_monitors`)
		check(t, db, `SELECT platforms='[{"platform":"openai","enabled":false,"models":["gpt-5.4"]}]'::jsonb FROM channel_monitor_v2_config`)
		check(t, db, `SELECT NOT EXISTS(SELECT FROM channel_monitor_histories) AND NOT EXISTS(SELECT FROM channel_monitor_daily_rollups)`)
		// An idle backend may still hold unflushed counters for the first run.
		// A new backend attributes all transaction-local writes to the replay.
		db.SetMaxIdleConns(0)
		tx, err := db.Begin()
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.Exec(cleanup)
		require.NoError(t, err)
		var writes int
		require.NoError(t, tx.QueryRow(`SELECT coalesce(sum(n_tup_ins+n_tup_upd+n_tup_del),0) FROM pg_stat_xact_user_tables`).Scan(&writes))
		require.Zero(t, writes)
	})

	t.Run("mixed channel keeps only supported prices in its active view", func(t *testing.T) {
		ctx := t.Context()
		db := fresh(t)
		exec(t, db, `
		INSERT INTO groups(id,name,platform,model_pricing) VALUES (55,'live','openai',
			'[{"models":["gpt-5.4"],"billing_mode":"token","input_price":0.000003},
			  {"platform":"retired","models":["legacy"],"billing_mode":"token"},
			  {"platform":"openai","models":["old-media"],"billing_mode":"image"}]');
		INSERT INTO channels(id,name,model_mapping) VALUES(60,'mixed','{"openai":{"custom":"gpt-5.4"},"retired":{"stale":"old"}}');
		INSERT INTO channel_groups (channel_id,group_id) VALUES(60,1),(60,55);
		INSERT INTO channel_model_pricing (channel_id,platform,billing_mode,models,input_price)
			VALUES (60,'openai','token','["gpt-5.4"]',0.000001),
			       (60,'retired','token','["stale"]',0.000002),
			       (60,'openai','image','["old-media"]',0.000004);
		INSERT INTO channel_account_stats_pricing_rules(id,channel_id,name,group_ids) VALUES(70,60,'cost','{55}');
		INSERT INTO channel_account_stats_model_pricing(rule_id,models,input_price) VALUES(70,'["gpt-5.4"]',0.000002);
		`)
		exec(t, db, cleanup)
		check(t, db, "SELECT count(*)=3 FROM channel_model_pricing WHERE channel_id=60")
		check(t, db, "SELECT platform='openai' FROM channel_account_stats_model_pricing WHERE rule_id=70")
		repo := repository.NewChannelRepository(db)
		client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
		groups := repository.NewAdminGroupRepository(client, db)
		channels := service.NewChannelService(repo, groups, nil, nil, nil)
		loaded, err := groups.GetByID(ctx, 55)
		require.NoError(t, err)
		require.Len(t, loaded.ModelPricing, 1)
		require.Equal(t, service.PlatformOpenAI, loaded.ModelPricing[0].Platform)
		ch, err := repo.GetByID(ctx, 60)
		require.NoError(t, err)
		require.Equal(t, []int64{55}, ch.GroupIDs)
		require.Len(t, ch.ModelPricing, 1)
		require.Len(t, ch.AccountStatsPricingRules, 1)
		require.Len(t, ch.AccountStatsPricingRules[0].Pricing, 1)
		require.Equal(t, service.PlatformOpenAI, ch.AccountStatsPricingRules[0].Pricing[0].Platform)
		require.Equal(t, map[string]map[string]string{"openai": {"custom": "gpt-5.4"}}, ch.ModelMapping)
		require.ErrorIs(t, repo.SetGroupIDs(ctx, 60, []int64{1}), service.ErrGroupNotFound)
		updated, err := channels.Update(ctx, 60, &service.UpdateChannelInput{Name: "supported"})
		require.NoError(t, err)
		require.Equal(t, []int64{55}, updated.GroupIDs)
		require.Len(t, updated.ModelPricing, 1)
		require.Equal(t, "gpt-5.4", channels.ResolveChannelMapping(ctx, 55, "custom").MappedModel)
		require.Nil(t, channels.GetChannelModelPricing(ctx, 55, "stale"))
		require.Nil(t, channels.GetChannelModelPricing(ctx, 55, "old-media"))
	})

	t.Run("redeeming a legacy or paused group rolls back consumption", func(t *testing.T) {
		ctx := t.Context()
		db := fresh(t)
		exec(t, db, cleanup)
		exec(t, db, user)
		client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
		users := repository.NewUserRepository(client, db)
		groups := repository.NewAdminGroupRepository(client, db)
		codes := repository.NewRedeemCodeRepository(client)
		subs := service.NewSubscriptionService(groups, repository.NewUserSubscriptionRepository(client), nil, client, nil)
		t.Cleanup(subs.Stop)
		redeem := service.NewRedeemService(codes, users, subs, nil, nil, client, nil, nil)
		for _, tc := range []struct {
			name, platform, status string
			allowed                bool
		}{
			{"legacy", "retired", service.StatusActive, false},
			{"paused", service.PlatformOpenAI, "inactive", false},
			{"openai", service.PlatformOpenAI, service.StatusActive, true},
		} {
			g, err := client.Group.Create().SetName(tc.name).SetStatus(tc.status).SetPlatform(tc.platform).SetSubscriptionType(service.SubscriptionTypeSubscription).Save(ctx)
			require.NoError(t, err)
			code := &service.RedeemCode{Type: service.RedeemTypeSubscription, Code: "test-" + tc.name, Status: service.StatusUnused, GroupID: &g.ID, ValidityDays: 7}
			require.NoError(t, codes.Create(ctx, code))
			_, err = redeem.Redeem(ctx, 42, code.Code)
			if tc.allowed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, service.ErrGroupNotAllowed)
			}
			saved, err := codes.GetByID(ctx, code.ID)
			require.NoError(t, err)
			if tc.allowed {
				require.Equal(t, service.StatusUsed, saved.Status)
			} else {
				require.Equal(t, service.StatusUnused, saved.Status)
				require.Nil(t, saved.UsedBy)
			}
		}
		check(t, db, "SELECT count(*)=1 AND bool_and(g.name='openai') FROM user_subscriptions s JOIN groups g ON g.id=s.group_id WHERE s.user_id=42")
	})

	t.Run("ledger lock before users, no leaked concurrent hold", func(t *testing.T) {
		db := fresh(t)
		exec(t, db, user+seedHold+"DELETE FROM usage_billing_dedup_archive")
		writer, err := db.Begin()
		require.NoError(t, err)
		defer func() { _ = writer.Rollback() }()
		_, err = writer.Exec(`INSERT INTO usage_billing_dedup(request_id,api_key_id,request_fingerprint) VALUES ('batch_image_hold:restore',7,'legacy')`)
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() {
			_, err := db.ExecContext(t.Context(), cleanup)
			done <- err
		}()
		require.Eventually(t, func() bool {
			var waiting bool
			err := db.QueryRow(`SELECT EXISTS(SELECT FROM pg_locks WHERE relation='usage_billing_dedup'::regclass
                AND NOT granted AND mode='ShareRowExclusiveLock')`).Scan(&waiting)
			return err == nil && waiting
		}, 3*time.Second, 20*time.Millisecond)
		_, err = writer.Exec("UPDATE users SET balance=balance-2.375,frozen_balance=frozen_balance+2.375 WHERE id=42")
		require.NoError(t, err)
		require.NoError(t, writer.Commit())
		require.ErrorContains(t, <-done, "frozen_balance")
		exec(t, db, reconcile)
		check(t, db, "SELECT balance=0 AND frozen_balance=0 FROM users WHERE id=42")
		exec(t, db, cleanup)
	})
	t.Run("five second lock timeout", func(t *testing.T) {
		db := fresh(t)
		tx, err := db.Begin()
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.Exec("LOCK TABLE users IN ROW EXCLUSIVE MODE")
		require.NoError(t, err)
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		_, err = db.ExecContext(ctx, cleanup)
		require.ErrorContains(t, err, "lock timeout")
		require.GreaterOrEqual(t, time.Since(start), 4900*time.Millisecond)
	})
}

// Exercise the real group assignment, credential read, gateway conversion,
// user balance debit and API-key quota. Only the external HTTP transport is fake.
func verifyFirstSIWCRequest(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := t.Context()
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Default.APIKeyPrefix = "sk-"
	cfg.Default.RateMultiplier = 1
	users := repository.NewUserRepository(client, db)
	groups := repository.NewAdminGroupRepository(client, db)
	accounts := repository.NewAdminAccountRepository(client, db, nil)
	keyRepo := repository.NewAPIKeyRepository(client, db)
	subs := repository.NewUserSubscriptionRepository(client)
	keys := service.NewAPIKeyService(keyRepo, users, groups, subs, nil, nil, cfg)
	billing := service.NewBillingService(cfg, nil)
	admin := service.NewAdminService(cfg, users, groups, accounts, nil, keyRepo, nil, nil, nil, nil, nil, nil, keys, client, nil, nil, subs, nil, nil, nil, nil, billing, nil)
	a, err := admin.CreateAccount(ctx, &service.CreateAccountInput{
		Name: "first", Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Concurrency: 3, Priority: 1,
		Credentials: map[string]any{"siwc_state": "ready", "client_id": "issued-test-client", "subject": "first",
			"ext_agent_host_id": "urn:uuid:9288a035-94d9-4327-a150-c088637a2d95",
			"scope":             "chatgpt.tokens.use.direct", "access_token": "access-fixture", "refresh_token": "refresh-fixture",
			"_token_version": 1, "expires_at": time.Now().Add(time.Hour).Unix()},
	})
	require.NoError(t, err)
	var gid int64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT group_id FROM account_groups WHERE account_id=$1", a.ID).Scan(&gid))
	var expected int64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT id FROM groups WHERE status='active' AND platform='openai' AND deleted_at IS NULL").Scan(&expected))
	require.Equal(t, expected, gid)
	u, err := client.User.Create().SetEmail("first@example.invalid").SetPasswordHash("hash").SetBalance(10).Save(ctx)
	require.NoError(t, err)
	k, err := keys.Create(ctx, u.ID, service.CreateAPIKeyRequest{Name: "first", GroupID: &gid, Quota: 1})
	require.NoError(t, err)
	key, err := keys.GetByKey(ctx, k.Key)
	require.NoError(t, err)
	require.NotNil(t, key.Group)
	require.NotNil(t, key.User)
	require.Equal(t, service.PlatformOpenAI, key.Group.Platform)
	payload := []byte(`{"model":"gpt-5.4","input":"test","stream":false}`)
	gateway := service.NewOpenAIGatewayService(accounts, repository.NewUsageLogRepository(client, db),
		repository.NewUsageBillingRepository(client, db), users, subs, nil, nil, cfg, nil, nil, billing, nil, nil,
		firstSIWCUpstream{t, a.ID}, service.NewDeferredService(accounts, nil, time.Minute),
		service.NewOpenAITokenProvider(accounts, nil, nil), nil, service.NewModelPricingResolver(nil, billing), nil, nil, nil, nil)
	inference, err := gateway.PrepareSIWCRequest(ctx, key, payload, false, "")
	require.NoError(t, err)
	selected, err := gateway.SelectSIWCAccount(ctx, gid, inference, nil)
	require.NoError(t, err)
	require.Equal(t, a.ID, selected.Account.ID)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", nil)
	result, failure := gateway.ForwardSIWC(c, selected.Account, inference)
	require.Nil(t, failure)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "resp_first")
	require.Equal(t, 1000, result.Usage.InputTokens)
	require.Equal(t, 100, result.Usage.OutputTokens)
	usage := &service.OpenAIRecordUsageInput{Result: result, APIKey: key, User: key.User, Account: selected.Account, APIKeyService: keys}
	require.NoError(t, gateway.RecordUsage(ctx, usage))
	require.NoError(t, gateway.RecordUsage(ctx, usage))
	var balance, quota float64
	var charges int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT u.balance,k.quota_used,
		(SELECT count(*) FROM usage_billing_dedup WHERE api_key_id=k.id)
		FROM users u JOIN api_keys k ON k.user_id=u.id WHERE k.id=$1`, k.ID).Scan(&balance, &quota, &charges))
	require.Equal(t, 1, charges)
	require.InDelta(t, 9.996, balance, 1e-8)
	require.InDelta(t, 0.004, quota, 1e-8)
}

type firstSIWCUpstream struct {
	t         *testing.T
	accountID int64
}

func (f firstSIWCUpstream) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	f.t.Helper()
	require.Equal(f.t, f.accountID, id)
	require.Equal(f.t, 3, concurrency)
	require.Empty(f.t, proxy)
	require.Equal(f.t, "https://api.openai.com/v1/responses", req.URL.String())
	require.Equal(f.t, "Bearer access-fixture", req.Header.Get("Authorization"))
	require.NotEmpty(f.t, req.Header.Get("Session-Id"))
	var body map[string]any
	require.NoError(f.t, json.NewDecoder(req.Body).Decode(&body))
	require.Equal(f.t, false, body["store"])
	require.Equal(f.t, true, body["stream"])
	require.Equal(f.t, "gpt-5.4", body["model"])
	const event = `data: {"type":"response.completed","response":{"id":"resp_first","object":"response","model":"gpt-5.4","status":"completed","output":[],"usage":{"input_tokens":1000,"output_tokens":100}}}

`
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"first-event"}}, Body: io.NopCloser(strings.NewReader(event))}, nil
}
