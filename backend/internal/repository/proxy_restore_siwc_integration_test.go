//go:build integration

package repository

import (
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (s *ProxyExpirySuite) TestRevertPreservesAdminPause() {
	original := s.mkProxy("original", service.FallbackModeDirect, nil, nil)
	backup := s.mkProxy("backup", service.FallbackModeNone, nil, nil)
	account := s.mkAccountWithProxy(backup)
	_, err := s.tx.ExecContext(s.ctx, `UPDATE accounts SET type='oauth',proxy_fallback_origin_id=$1,extra='{"admin_paused":true,"keep_me":true}'::jsonb WHERE id=$2`, original, account)
	s.Require().NoError(err)
	repo := newAccountRepositoryWithSQL(s.tx.Client(), s.tx, nil)
	s.Require().NoError(repo.RevertProxyFallback(s.ctx, account))
	s.Require().Equal(&original, s.accountProxyID(account))
	var raw []byte
	s.Require().NoError(scanSingleRow(s.ctx, s.tx, `SELECT extra FROM accounts WHERE id=$1`, []any{account}, &raw))
	var extra map[string]any
	s.Require().NoError(json.Unmarshal(raw, &extra))
	s.Equal(true, extra["admin_paused"])
	s.Equal(true, extra["keep_me"])
}
