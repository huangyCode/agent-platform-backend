package dto

import "time"

// 本文件是 mcp 资源的全部 service 出入参。开头是各操作共用的 McpOut 及它的行类型
// McpToolOut，其后按接口注册顺序排列各操作的 In：Page / Detail / Create / Update /
// Delete / StatusUpdate / Probe，In 与它专属的 Out 相邻。

// McpOut 一台 MCP Server 的完整状态，Detail / Create / Update / StatusUpdate / Probe
// 五个操作共用，列表行也是它。
//
// 与 ToolOut / AgentOut 同理，这是 §三「每个接口一套，不共用」的一处刻意例外：前端
// （src/service/mcp.ts）只声明了一个 Mcp 接口，这几个操作在真实契约里返回的就是同一种
// 形状（"写操作返回当前资源的完整表示"），字段要加是五处一起加。
type McpOut struct {
	McpNo       string
	Name        string
	Endpoint    string
	ParamSchema string
	Description string
	Sandbox     bool
	Image       string
	// Tools 探测缓存解析后的清单。entity 里它是一段 JSON 文本，这里是解析好的结构，
	// bean 拷不动（string → 切片），所以打 copier:"-" 挡掉，由 service 显式填。
	Tools []McpToolOut `copier:"-"`
	// ToolsSyncedAt 上次探测时间，nil = 还没探测过。用指针而不是零值时间：
	// "没探测过"和"1970 年探测过"必须分得开，前端据此显示「尚未探测」。
	ToolsSyncedAt *time.Time
	Status        string
	CreatedBy     string
	CreatedAt     time.Time
}

// McpToolOut Server 暴露的一个工具。InputSchema 是 JSON Schema 原文文本。
type McpToolOut struct {
	Name        string
	Description string
	InputSchema string
}

// McpPageIn MCP 分页入参。
type McpPageIn struct {
	Search   string
	Status   string
	PageNum  int
	PageSize int
}

// McpPageOut 分页出参。
type McpPageOut struct {
	Items []McpOut
	Total int64
}

// McpDetailIn 详情入参。
type McpDetailIn struct {
	McpNo string
}

// McpCreateIn 新建入参。没有 Tools：新注册的 MCP 工具缓存一定是空的，等探测写入。
type McpCreateIn struct {
	Name        string
	Endpoint    string
	ParamSchema string
	Description string
	Sandbox     bool
	Image       string
	CreatedBy   string
}

// McpUpdateIn 编辑入参。出参复用 McpOut。
type McpUpdateIn struct {
	McpNo       string
	Name        string
	Endpoint    string
	ParamSchema string
	Description string
	Sandbox     bool
	Image       string
}

// McpDeleteIn 删除入参。
type McpDeleteIn struct {
	McpNo string
}

// McpStatusUpdateIn 启用 / 禁用入参。出参复用 McpOut。
type McpStatusUpdateIn struct {
	McpNo  string
	Status string
}

// McpProbeIn 重新探测入参。出参复用 McpOut——探测完前端要拿整份新状态刷新详情页，
// 只回工具清单的话 toolsSyncedAt 还得再查一次。
type McpProbeIn struct {
	McpNo string
}
