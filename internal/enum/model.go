package enum

// ModelProvider 模型供应商，对齐前端 src/service/model.ts 的 ModelProvider。
//
// 它决定的是**转发时按谁的协议拼请求**，不是分类标签：anthropic 走 /v1/messages，
// openai 走 /v1/chat/completions，custom 指自建或任何兼容 OpenAI 接口的服务。
// 加新供应商要同时改网关的转发实现，光在这里加一行没用。
type ModelProvider string

const (
	ProviderAnthropic ModelProvider = "anthropic"
	ProviderOpenAI    ModelProvider = "openai"
	ProviderCustom    ModelProvider = "custom" // 自建或兼容接口
)

func (p ModelProvider) String() string { return string(p) }
