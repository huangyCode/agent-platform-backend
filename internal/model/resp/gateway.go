package resp

// 本文件是网关编译相关的只读出参：AgentPreview（编译预览）。
// 字段对齐前端契约 GatewayPreview（src/service/agent.ts）。
//
// ⚠ McpResp / McpToolResp 原来也在这里（那时 MCP 只有网关这一个只读读取面），
// MCP 正式域落地后按「一个资源一个文件」搬去了 resp/mcp.go。

// AgentPreviewResp 网关编译预览——这个智能体被调用时实际会拿到什么。
// 由 GatewayService 用**与真实编译同一套逻辑**算出（前端预览=真实编译结果），
// 不含模型密钥等连接信息。
type AgentPreviewResp struct {
	Model            PreviewModel  `json:"model"`
	SystemPrompt     string        `json:"systemPrompt"`
	SkillFragment    string        `json:"skillFragment"`
	SubAgentFragment string        `json:"subAgentFragment"`
	Tools            []PreviewTool `json:"tools"`
}

// PreviewModel 预览里的模型取值结果。From 的取值对齐前端字面量：
// 智能体默认 / 平台默认 / 未配置（预览没有"请求指定"一级——那要有请求体才存在）。
type PreviewModel struct {
	Name          string `json:"name"`
	From          string `json:"from"`
	SupportsTools bool   `json:"supportsTools"`
}

// PreviewTool 本次请求实际会带上的一个工具声明。
// Source：tool=工具域绑定；mcp=绑定 MCP 展开；gateway=运行时自动注入（read_skill）。
type PreviewTool struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Note   string `json:"note,omitempty"`
}
