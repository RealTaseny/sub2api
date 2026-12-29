//go:build e2e

package integration

import (
	"crypto/rand"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func loginTestUser(t *testing.T, email, password string) string {
	t.Helper()
	login := e2eJSON(t, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": password})
	token := gjson.GetBytes(login, "data.access_token").String()
	require.NotEmpty(t, token)
	return token
}

func TestUserRegistrationAndLogin(t *testing.T) {
	domain := e2eSetting(t, "SUB2API_E2E_REGISTRATION_DOMAIN")
	email := "gateway-test-" + strings.ToLower(rand.Text()) + "@" + domain
	password := rand.Text() + "!4hX"
	e2eJSON(t, http.MethodPost, "/api/v1/auth/register", "", map[string]string{"email": email, "password": password})
	token := loginTestUser(t, email, password)
	me := e2eJSON(t, http.MethodGet, "/api/v1/auth/me", token, nil)
	require.Equal(t, email, gjson.GetBytes(me, "data.email").String())
}

func TestAPIKeyLifecycle(t *testing.T) {
	group, err := strconv.ParseInt(e2eSetting(t, "SUB2API_E2E_GROUP_ID"), 10, 64)
	require.NoError(t, err)
	require.Positive(t, group)
	token := loginTestUser(t, e2eSetting(t, "ADMIN_EMAIL"), e2eSetting(t, "ADMIN_PASSWORD"))
	created := e2eJSON(t, http.MethodPost, "/api/v1/keys", token, map[string]any{"name": "e2e-" + rand.Text(), "group_id": group})
	id := gjson.GetBytes(created, "data.id").Int()
	require.Positive(t, id)
	t.Cleanup(func() {
		e2eJSON(t, http.MethodDelete, "/api/v1/keys/"+strconv.FormatInt(id, 10), token, nil)
	})
	key := gjson.GetBytes(created, "data.key").String()
	require.NotEmpty(t, key)
	require.Equal(t, group, gjson.GetBytes(created, "data.group_id").Int())
	models := e2eJSON(t, http.MethodGet, "/v1/models", key, nil)
	require.Equal(t, "list", gjson.GetBytes(models, "object").String())
	stats := e2eJSON(t, http.MethodGet, "/api/v1/usage/dashboard/stats", token, nil)
	require.True(t, gjson.GetBytes(stats, "data").IsObject())
}
