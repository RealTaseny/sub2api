package adminaccess

import "testing"

func TestStatisticsAndOpenAIPermissions(t *testing.T) {
	for action, routes := range map[string][]string{
		"accounts.stats.read": {"GET /accounts/:id/today-stats", "POST /accounts/today-stats/batch", "GET /accounts/:id/stats"},
		"accounts.usage.read": {"POST /accounts/usage/batch"},
	} {
		p := Policy{Rules: []Rule{{Permissions: []string{action}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}}}}
		if err := ValidatePolicy(p); err != nil {
			t.Errorf("%s: %v", action, err)
		}
		for _, route := range routes {
			var method, path string
			for i, c := range route {
				if c == ' ' {
					method, path = route[:i], route[i+1:]
					break
				}
			}
			if !RouteAllowed(p, method, "/api/v1/admin"+path) {
				t.Errorf("%s 无法进入 %s", action, route)
			}
		}
	}
}

func TestRestrictedKeyCannotEnrollOrReadCredentials(t *testing.T) {
	for _, entry := range PermissionCatalog() {
		p := Policy{GlobalPermissions: []string{entry.ID}, Rules: []Rule{{Permissions: []string{entry.ID}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}}}}
		for _, path := range []string{"/openai/create-from-oauth", "/openai/import-siwc", "/accounts", "/accounts/data", "/openai/accounts/:id/complete-reauth"} {
			if RouteAllowed(p, "POST", "/api/v1/admin"+path) {
				t.Errorf("permission %s allowed %s", entry.ID, path)
			}
		}
	}
}
