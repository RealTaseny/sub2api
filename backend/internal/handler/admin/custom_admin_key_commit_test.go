//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type scopedCommitInvalidator struct {
	ids                 []int64
	transactionContexts int
}

func (s *scopedCommitInvalidator) InvalidateToken(ctx context.Context, account *service.Account) error {
	s.ids = append(s.ids, account.ID)
	if dbent.TxFromContext(ctx) != nil {
		s.transactionContexts++
	}
	return nil
}

type scopedCommitAccounts struct {
	service.AdminService
	fail bool
}

func (*scopedCommitAccounts) ScopedAdminList(context.Context, pagination.PaginationParams, string, string, string, string, int64) ([]service.Account, int64, error) {
	panic("不应查询列表")
}
func (s *scopedCommitAccounts) ScopedAdminWrite(_ context.Context, id int64, _ string, _ map[string]json.RawMessage, _ func(context.Context, *service.Account) (*service.Account, error)) (*service.Account, error) {
	if s.fail {
		return nil, errors.New("模拟写入失败")
	}
	return &service.Account{ID: id, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}, nil
}

func TestScopedAdminCredentialWritesInvalidateAfterCommit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, endpoint := range []string{"single", "bulk"} {
		for _, mode := range []string{"commit", "rollback", "commit_failure", "write_failure", "name_only"} {
			t.Run(endpoint+"/"+mode, func(t *testing.T) {
				db, mock, err := sqlmock.New()
				require.NoError(t, err)
				defer func() { _ = db.Close() }()
				client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
				mock.ExpectBegin()
				tx, err := client.Tx(context.Background())
				require.NoError(t, err)
				ctx := dbent.NewTxContext(context.Background(), tx)
				ctx = adminaccess.WithPrincipal(ctx, &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{"accounts.credentials"}, AllGroups: true}}}})
				cache := &scopedCommitInvalidator{}
				h := &AccountHandler{adminService: &scopedCommitAccounts{fail: mode == "write_failure"}, tokenCacheInvalidator: cache}
				r := gin.New()
				r.Use(func(c *gin.Context) { c.Request = c.Request.WithContext(ctx) })
				r.Use(h.ScopedAdminKeyAccounts)
				r.PUT("/api/v1/admin/accounts/:id", func(*gin.Context) { t.Fatal("不得进入完整管理员处理器") })
				r.POST("/api/v1/admin/accounts/bulk-update", func(*gin.Context) { t.Fatal("不得进入完整管理员处理器") })
				method, path, body := "PUT", "/api/v1/admin/accounts/7", `{"credentials":{"access_token":"fixture"}}`
				if mode == "name_only" {
					body = `{"name":"新名称"}`
				}
				if endpoint == "bulk" {
					method, path = "POST", "/api/v1/admin/accounts/bulk-update"
					body = `{"account_ids":[7],` + body[1:]
				}
				req := httptest.NewRequest(method, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				want := 200
				if mode == "write_failure" && endpoint == "single" {
					want = 503
				}
				require.Equal(t, want, w.Code, w.Body.String())
				require.Empty(t, cache.ids, "事务提交前不得使令牌缓存失效")
				switch mode {
				case "rollback", "write_failure":
					mock.ExpectRollback()
					require.NoError(t, tx.Rollback())
				case "commit_failure":
					mock.ExpectCommit().WillReturnError(errors.New("提交失败"))
					require.Error(t, tx.Commit())
				default:
					mock.ExpectCommit()
					require.NoError(t, tx.Commit())
				}
				if mode == "commit" {
					require.Equal(t, []int64{7}, cache.ids)
				} else {
					require.Empty(t, cache.ids)
				}
				require.Zero(t, cache.transactionContexts, "提交后的缓存清理不能携带已关闭事务")
				require.NoError(t, mock.ExpectationsWereMet())
			})
		}
	}
}
