//go:build unit

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestScopedAdminAccountListScopesCountAndPageInSQL(t *testing.T) {
	var countScope string
	matcher := sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		if !strings.Contains(actual, `"type"`) || !strings.Contains(actual, `"account_groups"`) || !strings.Contains(actual, " OR ") {
			return fmt.Errorf("查询缺少完整规则: %s", actual)
		}
		where := actual[strings.Index(actual, " WHERE "):]
		if i := strings.Index(where, " ORDER BY "); i >= 0 {
			where = where[:i]
		}
		if i := strings.Index(where, " LIMIT "); i >= 0 {
			where = where[:i]
		}
		if expected == "count" {
			countScope = where
		} else {
			if where != countScope {
				return fmt.Errorf("分页和统计范围不同")
			}
			// 允许模型映射子字段投影，禁止读取完整 credentials。
			projected := strings.ReplaceAll(actual, `"accounts"."credentials"->'model_mapping' AS model_mapping`, "model_mapping")
			if strings.Contains(projected, `"credentials"`) || strings.Contains(projected, `"extra"`) {
				return fmt.Errorf("读取了敏感字段")
			}
		}
		return nil
	})
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	defer func() { _ = client.Close() }()
	repo := newAccountRepositoryWithSQL(client, db, nil)
	mock.ExpectQuery("count").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("page").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	principal := &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read"}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}},
		{Permissions: []string{"accounts.read"}, GroupIDs: []int64{2}, AccountTypes: []string{"apikey"}},
	}}}
	_, total, err := repo.ScopedAdminList(adminaccess.WithPrincipal(context.Background(), principal), pagination.PaginationParams{Page: 1, PageSize: 20}, "", "", "", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 0 {
		t.Fatal(total)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestScopedAdminAccountListPostgresRulesAndPagination(t *testing.T) {
	dsn := os.Getenv("SCOPED_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("需要独立 SCOPED_ADMIN_TEST_DSN")
	}
	base, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := fmt.Sprintf("scoped_list_test_%d", time.Now().UnixNano())
	_, err = base.Exec(`CREATE SCHEMA ` + schema)
	require.NoError(t, err)
	db, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() {
		_ = client.Close()
		_, _ = base.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		_ = base.Close()
	})
	// 最小数据集刻意交叉分组、类型和平台，防止不同规则被拆开组合。
	_, err = db.Exec(`CREATE TABLE accounts (
		id BIGINT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', notes TEXT, platform TEXT NOT NULL,
		type TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active', schedulable BOOLEAN NOT NULL DEFAULT true,
		concurrency INT NOT NULL DEFAULT 1, priority INT NOT NULL DEFAULT 1, credentials JSONB DEFAULT '{}', expires_at TIMESTAMPTZ, rate_limit_reset_at TIMESTAMPTZ, overload_until TIMESTAMPTZ, temp_unschedulable_until TIMESTAMPTZ, deleted_at TIMESTAMPTZ
	);
	CREATE TABLE account_groups(account_id BIGINT, group_id BIGINT, priority INT DEFAULT 50, created_at TIMESTAMPTZ DEFAULT NOW());
	INSERT INTO accounts(id,platform,type) VALUES
	(1,'openai','oauth'), (2,'openai','apikey'), (3,'openai','oauth'),
	(4,'openai','apikey'), (5,'anthropic','oauth'), (6,'openai','oauth');
	INSERT INTO account_groups(account_id,group_id) VALUES (1,1),(1,2),(2,1),(3,2),(4,2),(5,1);`)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE accounts SET credentials = '{"model_mapping":{"alias":"target","invalid":{"token":"NESTED_SECRET"}},"access_token":"TOKEN_SECRET","refresh_token":"REFRESH_SECRET","api_key":"KEY_SECRET","base_url":"URL_SECRET"}' WHERE id=1`)
	require.NoError(t, err)
	repo := newAccountRepositoryWithSQL(client, db, nil)
	principal := &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read"}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}, Platforms: []string{"openai"}},
		{Permissions: []string{"accounts.read"}, GroupIDs: []int64{2}, AccountTypes: []string{"apikey"}, Platforms: []string{"openai"}},
	}}}
	ctx := adminaccess.WithPrincipal(context.Background(), principal)
	for page, wantID := range []int64{1, 4} {
		rows, total, listErr := repo.ScopedAdminList(ctx, pagination.PaginationParams{Page: page + 1, PageSize: 1}, "", "", "", "", 0)
		require.NoError(t, listErr)
		require.EqualValues(t, 2, total)
		require.Len(t, rows, 1)
		require.Equal(t, wantID, rows[0].ID)
		if wantID == 1 {
			require.Equal(t, map[string]any{"model_mapping": map[string]string{"alias": "target"}}, rows[0].Credentials)
		} else {
			require.Empty(t, rows[0].Credentials)
		}
	}
	// 缺失、清空及错误形状都应保留可读取列表，不回传嵌套对象或凭证。
	for _, credentials := range []string{`{}`, `{"model_mapping":null}`, `{"model_mapping":{}}`, `{"model_mapping":[]}`, `{"model_mapping":"invalid"}`, `{"model_mapping":{"bad":{"token":"SECRET"},"number":1},"access_token":"SECRET"}`} {
		_, err = db.Exec(`UPDATE accounts SET credentials=$1::jsonb WHERE id=4`, credentials)
		require.NoError(t, err)
		rows, total, listErr := repo.ScopedAdminList(ctx, pagination.PaginationParams{Page: 2, PageSize: 1}, "", "", "", "", 0)
		require.NoError(t, listErr)
		require.EqualValues(t, 2, total)
		require.Len(t, rows, 1)
		require.EqualValues(t, 4, rows[0].ID)
		require.Empty(t, rows[0].Credentials)
	}
	principal.Policy.Rules = []adminaccess.Rule{{Permissions: []string{"accounts.read"}, AllGroups: true, AccountTypes: []string{"oauth"}}}
	rows, total, err := repo.ScopedAdminList(ctx, pagination.DefaultPagination(), "", "", "", "", 0)
	require.NoError(t, err)
	require.EqualValues(t, 3, total, "全部分组不包含无分组账户")
	require.Len(t, rows, 3)
	principal.Policy.Rules[0].IncludeUngrouped = true
	_, total, err = repo.ScopedAdminList(ctx, pagination.DefaultPagination(), "", "", "", "", 0)
	require.NoError(t, err)
	require.EqualValues(t, 4, total)
}
