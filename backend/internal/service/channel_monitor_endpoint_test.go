//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateMonitorEndpoint_BasePath(t *testing.T) {
	for _, endpoint := range []string{
		"https://8.8.8.8",
		"https://8.8.8.8/relay",
		"https://8.8.8.8/relay/",
		"https://8.8.8.8/relay/v1",
		"https://8.8.8.8/tenant%2Fone/relay",
	} {
		t.Run(endpoint, func(t *testing.T) {
			require.NoError(t, validateEndpoint(endpoint))
		})
	}

	for _, tc := range []struct {
		endpoint string
		want     error
	}{
		{"http://8.8.8.8/relay", ErrChannelMonitorEndpointScheme},
		{"https://8.8.8.8/relay?key=secret", ErrChannelMonitorEndpointPath},
		{"https://8.8.8.8/relay#fragment", ErrChannelMonitorEndpointPath},
		{"https://127.0.0.1/relay", ErrChannelMonitorEndpointPrivate},
		{"https://10.0.0.1/relay", ErrChannelMonitorEndpointPrivate},
		{"https://169.254.169.254/relay", ErrChannelMonitorEndpointPrivate},
		{"https://[::1]/relay", ErrChannelMonitorEndpointPrivate},
		{"https://[fd00::1]/relay", ErrChannelMonitorEndpointPrivate},
		{"https:///relay", ErrChannelMonitorInvalidEndpoint},
		{"https://bad:key@8.8.8.8", ErrChannelMonitorInvalidEndpoint},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			require.ErrorIs(t, validateEndpoint(tc.endpoint), tc.want)
		})
	}
}

func TestJoinMonitorURL_DoesNotMatchHostOrEncodedSlash(t *testing.T) {
	require.Equal(t, "https://v1/v1/responses", joinURL("https://v1", "/v1/responses"))
	require.Equal(t, "https://relay.example/tenant%2Fv1/v1/responses",
		joinURL("https://relay.example/tenant%2Fv1", "/v1/responses"))
}

func TestJoinMonitorURL_VersionSuffixBase(t *testing.T) {
	require.Equal(t, "https://api.openai.com/v1/chat/completions",
		joinURL("https://api.openai.com/v1", "/v1/chat/completions"))
	require.Equal(t, "https://relay.example/api/v3/v1/chat/completions",
		joinURL("https://relay.example/api/v3/", "/v1/chat/completions"))
	require.Equal(t, "https://relay.example/v1/chat/completions",
		joinURL("https://relay.example", "/v1/chat/completions"))
}

func TestNormalizeMonitorEndpoint_PreservesBasePath(t *testing.T) {
	require.Equal(t, "https://relay.example/relay",
		normalizeEndpoint("  https://relay.example/relay/  "))
	require.Equal(t, "https://relay.example/tenant%2Fone/relay/v1",
		normalizeEndpoint("https://relay.example/tenant%2Fone/relay/v1/"))
}

func TestCallProvider_BasePath(t *testing.T) {
	swapMonitorHTTPClient(t)
	requests := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.RequestURI
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(server.Close)

	for _, tc := range []struct {
		name     string
		provider string
		apiMode  string
		basePath string
		wantPath string
	}{
		{"chat origin", MonitorProviderOpenAI, "", "", "/v1/chat/completions"},
		{"responses prefix", MonitorProviderOpenAI, MonitorAPIModeResponses, "/relay", "/relay/v1/responses"},
		{"version lookalike", MonitorProviderOpenAI, "", "/relay/v10", "/relay/v10/v1/chat/completions"},
		{"encoded prefix", MonitorProviderOpenAI, "", "/tenant%2Fone", "/tenant%2Fone/v1/chat/completions"},
		{"openai chat version", MonitorProviderOpenAI, "", "/relay/v1/", "/relay/v1/chat/completions"},
		{"openai responses version", MonitorProviderOpenAI, MonitorAPIModeResponses, "/relay/v1", "/relay/v1/responses"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, status, err := callProvider(context.Background(), tc.provider,
				server.URL+tc.basePath, "test-key", "test-model", "hello", &CheckOptions{APIMode: tc.apiMode})
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, status)
			require.Equal(t, tc.wantPath, <-requests)
		})
	}
}
