//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestOpenAIPlatformCatalog(t *testing.T) {
	catalog := BuildPlatformCatalog()
	data, err := json.Marshal(catalog)
	require.NoError(t, err)
	require.JSONEq(t, `{"platforms":[{"id":"openai","display_name":"OpenAI","gateway":"openai","cn_provider":false,"litellm_provider":"openai"}]}`, string(data))
	catalog.Platforms[0].ID = "mutated"
	require.Equal(t, PlatformOpenAI, BuildPlatformCatalog().Platforms[0].ID)
	require.Equal(t, []string{PlatformOpenAI}, domain.ConcretePlatformIDs())
	for _, id := range []string{"", "retired", "composite", PlatformOpenAI} {
		_, ok := domain.LookupPlatform(id)
		require.Equal(t, id == PlatformOpenAI, ok)
		require.Equal(t, ok, domain.IsGroupPlatform(id))
		require.Equal(t, ok, domain.IsConcretePlatform(id))
		require.Equal(t, ok, domain.UsesOpenAIGateway(id))
	}
}
