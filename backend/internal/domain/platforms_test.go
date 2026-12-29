package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIPlatformCatalog(t *testing.T) {
	require.Equal(t, []string{"openai"}, ConcretePlatformIDs())
	entries := Platforms()
	require.Len(t, entries, 1)
	require.True(t, UsesOpenAIGateway(PlatformOpenAI))
	require.Equal(t, PlatformOpenAI, entries[0].LiteLLMProvider)
	entries[0].ID = "mutated"
	require.Equal(t, PlatformOpenAI, Platforms()[0].ID)
	for _, retired := range []string{"anthropic", "gemini", "antigravity", "grok", "composite", "apikey", "", "openai "} {
		_, ok := LookupPlatform(retired)
		require.False(t, ok)
		require.False(t, IsConcretePlatform(retired))
		require.False(t, IsGroupPlatform(retired))
		require.False(t, UsesOpenAIGateway(retired))
	}
}
