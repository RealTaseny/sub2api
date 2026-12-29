//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 共享母本的副本命中预解析缓存时不计算签名：此处故意原地改写共享的原始映射，
// 只用来观察副本走的是免签名路径（生产代码不会原地修改该 map）。
func TestAccountPrepareSharedSnapshot_CopiesReusePreparedMappingWithoutSignature(t *testing.T) {
	rawMapping := map[string]any{"gpt-sonnet": "sonnet-a"}
	master := &Account{
		Platform:    PlatformOpenAI,
		Credentials: map[string]any{"model_mapping": rawMapping},
	}
	master.PrepareSharedSnapshot()

	replica := *master
	require.Equal(t, map[string]string{"gpt-sonnet": "sonnet-a"}, replica.GetModelMapping())

	rawMapping["gpt-sonnet"] = "sonnet-b"
	require.Equal(t, "sonnet-a", replica.GetModelMapping()["gpt-sonnet"],
		"the shared fast path must not recompute the signature")
	require.Equal(t, "sonnet-a", replica.GetMappedModel("gpt-sonnet"))

	// 未标记为共享的账号仍按签名检出原地改写。
	plainRaw := map[string]any{"gpt-sonnet": "sonnet-a"}
	plain := &Account{
		Platform:    PlatformOpenAI,
		Credentials: map[string]any{"model_mapping": plainRaw},
	}
	require.Equal(t, "sonnet-a", plain.GetModelMapping()["gpt-sonnet"])
	plainRaw["gpt-sonnet"] = "sonnet-b"
	require.Equal(t, "sonnet-b", plain.GetModelMapping()["gpt-sonnet"])
}

func TestAccountPrepareSharedSnapshot_ReplacedCredentialsFallBackToSignaturePath(t *testing.T) {
	master := &Account{
		Platform:    PlatformOpenAI,
		Credentials: map[string]any{"model_mapping": map[string]any{"gpt-sonnet": "sonnet-a"}},
	}
	master.PrepareSharedSnapshot()

	replica := *master
	replacedRaw := map[string]any{"gpt-sonnet": "sonnet-b"}
	replica.Credentials = map[string]any{"model_mapping": replacedRaw}
	require.Equal(t, "sonnet-b", replica.GetModelMapping()["gpt-sonnet"])

	// 重建后副本回到普通路径：同一 map 的原地改写由签名检出。
	replacedRaw["gpt-sonnet"] = "sonnet-c"
	require.Equal(t, "sonnet-c", replica.GetModelMapping()["gpt-sonnet"])

	// 母本不受副本重建影响。
	require.Equal(t, "sonnet-a", master.GetModelMapping()["gpt-sonnet"])
}

func TestAccountPrepareSharedSnapshot_MappingLengthChangeRebuilds(t *testing.T) {
	rawMapping := map[string]any{"gpt-sonnet": "sonnet-a"}
	master := &Account{
		Platform:    PlatformOpenAI,
		Credentials: map[string]any{"model_mapping": rawMapping},
	}
	master.PrepareSharedSnapshot()

	replica := *master
	rawMapping["gpt-opus"] = "opus-a"
	require.Equal(t, "opus-a", replica.GetModelMapping()["gpt-opus"])
}

func TestAccountPrepareSharedSnapshot_NilAccountAndNoMapping(t *testing.T) {
	var nilAccount *Account
	require.NotPanics(t, nilAccount.PrepareSharedSnapshot)

	master := &Account{Platform: PlatformOpenAI}
	master.PrepareSharedSnapshot()
	replica := *master
	require.Nil(t, replica.GetModelMapping())
	require.Equal(t, "gpt-sonnet", replica.GetMappedModel("gpt-sonnet"))
}
