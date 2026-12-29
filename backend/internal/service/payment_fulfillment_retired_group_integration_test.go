//go:build integration

package service

import (
	"context"
	"database/sql"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/migrate"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

func TestRetiredGroupPaymentPostgres(t *testing.T) {
	ctx := t.Context()
	pg, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.BasicWaitStrategies())
	if pg != nil {
		t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	}
	require.NoError(t, err)
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	require.NoError(t, migrate.Create(ctx, client.Schema, []*schema.Table{
		migrate.UsersTable, migrate.PaymentOrdersTable, migrate.PaymentAuditLogsTable, migrate.PaymentProviderInstancesTable,
	}))
	_, err = db.ExecContext(ctx, "CREATE UNIQUE INDEX order_audit_once ON payment_audit_logs(order_id,action)")
	require.NoError(t, err)
	verifyRetiredGroupSettlement(t, client, OrderStatusCancelled, true, true)
	_, err = db.ExecContext(ctx, `TRUNCATE users,payment_orders,payment_provider_instances,payment_audit_logs`)
	require.NoError(t, err)
	verifyRetiredGroupSettlement(t, client, OrderStatusExpired, false, true)
}
