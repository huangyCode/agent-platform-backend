package resp

// 本文件是 mcp 资源的全部 HTTP 出参：共用的 McpResp、它的行类型 McpToolResp，
// 与分页别名 McpPage。字段对齐前端契约 Mcp / McpTool（src/service/mcp.ts）。
//
// ⚠ 这两个类型原来住在 resp/gateway.go——那时 MCP 只有网关的只读目录一个读取面。
// MCP 正式域落地后按「一个资源一个文件」搬到这里，gateway.go 只留编译预览。

// McpResp 一台 MCP Server。Detail / Create / Update / StatusUpdate / Probe 以及列表行
// 共用同一个类型——理由见 model/dto/mcp.go 里 McpOut 的注释。
type McpResp struct {
	McpNo       string        `json:"mcpNo"`
	Name        string        `json:"name"`
	Endpoint    string        `json:"endpoint"`
	ParamSchema string        `json:"paramSchema"`
	Description string        `json:"description"`
	Sandbox     bool          `json:"sandbox"`
	Image       string        `json:"image"`
	Tools       []McpToolResp `json:"tools"`
	// ToolsSyncedAt 上次探测时间。omitempty：没探测过时前端判的是「字段不存在」，
	// 出一个空串会让 `toolsSyncedAt ? ... : '尚未探测'` 走对分支但语义含糊。
	ToolsSyncedAt string `json:"toolsSyncedAt,omitempty"`
	Status        string `json:"status"`
	CreatedBy     string `json:"createdBy"`
	CreatedAt     string `json:"createdAt"`
}

// McpToolResp MCP Server 暴露的一个工具（tools/list 探测缓存里的条目）。
type McpToolResp struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema string `json:"inputSchema"`
}

// McpPage 分页后的 MCP 列表。列表行就是 McpResp，见上面的注释。
type McpPage = PageResp[McpResp]
