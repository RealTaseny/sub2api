package domain

type PlatformGateway string

const PlatformGatewayOpenAI PlatformGateway = "openai"

type PlatformSpec struct {
	CNProvider  bool            `json:"cn_provider"`
	ID          string          `json:"id"`
	DisplayName string          `json:"display_name"`
	Gateway     PlatformGateway `json:"gateway"`
	// LiteLLMProvider 是定价目录中的 provider 名；空表示不支持从定价目录同步模型。
	LiteLLMProvider string `json:"litellm_provider,omitempty"`
}

var platformList = []PlatformSpec{
	{ID: PlatformOpenAI, DisplayName: "OpenAI", Gateway: PlatformGatewayOpenAI, LiteLLMProvider: "openai"},
}

func Platforms() []PlatformSpec { return append([]PlatformSpec(nil), platformList...) }
func LookupPlatform(id string) (PlatformSpec, bool) {
	if id != PlatformOpenAI {
		return PlatformSpec{}, false
	}
	return platformList[0], true
}
func IsConcretePlatform(id string) bool { return id == PlatformOpenAI }
func IsGroupPlatform(id string) bool    { return id == PlatformOpenAI }
func ConcretePlatformIDs() []string     { return []string{PlatformOpenAI} }
func UsesOpenAIGateway(id string) bool  { return id == PlatformOpenAI }
