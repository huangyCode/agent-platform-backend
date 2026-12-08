package entity

import (
	"encoding/json"
	"time"
)

// Mcp 注册的 MCP Server，对应表 ap_mcp——表结构以 sql/init/01-建表.sql 为准，
// **不进 AutoMigrate**。字段对齐前端契约（agent-platform-web/src/service/mcp.ts）。
//
// ⚠ 本期只有网关读取：组装快照时把 Tools 探测缓存展开进 toolSpecs（type=mcp），
// 执行通道在 worker 侧（下期，工具链负责人）。CRUD 与 tools/list 探测机制也是下期（能力层负责人），
// 本期 tools 列由种子 SQL/手工灌入。
type Mcp struct {
	ID uint `gorm:"primaryKey"`

	McpNo string `gorm:"column:mcp_no"`
	// Name 唯一，展示与排查用；模型看到的名字是 Tools 里各条目的 name。
	Name string
	// Endpoint MCP 调用地址（SSE / streamable HTTP 端点）。
	Endpoint string
	// ParamSchema 初始化 MCP Server 时透传的配置 JSON。
	ParamSchema string `gorm:"column:param_schema"`
	Description string

	Sandbox bool
	Image   string

	// Tools 该 Server 暴露的工具清单缓存（JSON 数组文本，元素形状见 McpTool）。
	// **不是注册时人填的**——真实来源是平台连上 server 调 tools/list 探测（下期做）。
	Tools string
	// ToolsSyncedAt 上次探测时间，NULL = 还没探测过。
	ToolsSyncedAt *time.Time `gorm:"column:tools_synced_at"`

	// Status enabled / disabled。
	Status string

	CreatedBy string `gorm:"column:created_by"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Mcp) TableName() string { return "ap_mcp" }

// McpTool Tools 列 JSON 数组的元素，与 mcp.ts 的 McpTool 对齐。
// InputSchema 是 JSON Schema 原文文本（探测回来的，不是人填的）。
type McpTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema string `json:"inputSchema"`
	// ReadOnly MCP 工具声明的 readOnlyHint；nil = 没声明，平台按有副作用处理（宁严勿松）。
	ReadOnly *bool `json:"readOnly,omitempty"`
}

// UnmarshalMcpTools 解析 Tools 列。空串 / "null" 都当"还没探测过"，返回空清单不报错；
// 损坏的 JSON 报错，由调用方带上 server 信息包装。
func UnmarshalMcpTools(raw string) ([]McpTool, error) {
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var tools []McpTool
	if err := json.Unmarshal([]byte(raw), &tools); err != nil {
		return nil, err
	}
	return tools, nil
}
