package dto

import "time"

// 本文件是 tool 资源的全部 service 出入参。开头是各操作共用的 ToolOut，
// 其后按接口注册顺序排列各操作的 In：Page / Detail / Create / Update / Delete /
// StatusUpdate，In 与它专属的 Out 相邻。

// ToolOut 工具的完整状态，Detail / Create / Update / StatusUpdate 四个操作共用。
//
// 与 AgentOut 同理，这是 §三「每个接口一套，不共用」的一处刻意例外：前端
// （src/service/tool.ts）只声明了一个 Tool 接口，这几个操作在真实契约里返回的就是
// 同一种形状（"写操作返回当前资源的完整表示"）。列表行也是它——工具的列表页和详情
// 渲染同一个对象，没有"列表不该看到某个字段"的问题。
type ToolOut struct {
	ToolNo      string
	Name        string
	Endpoint    string
	ParamSchema string
	Description string
	Sandbox     bool
	Image       string
	SideEffect  bool
	ToolType    string
	Status      string
	CreatedBy   string
	CreatedAt   time.Time
}

// ToolPageIn 工具分页入参。
type ToolPageIn struct {
	Search   string
	Status   string
	PageNum  int
	PageSize int
}

// ToolPageOut 分页出参。多返回一个统计字段时签名不变，调用方不用改——
// 这是出参也用结构体而不是 ([]Item, int64, error) 的理由。
type ToolPageOut struct {
	Items []ToolOut
	Total int64
}

// ToolDetailIn 详情入参。
type ToolDetailIn struct {
	ToolNo string
}

// ToolCreateIn 新建入参。
type ToolCreateIn struct {
	Name        string
	Endpoint    string
	ParamSchema string
	Description string
	Sandbox     bool
	Image       string
	SideEffect  bool
	CreatedBy   string
}

// ToolUpdateIn 编辑入参。出参复用 ToolOut。
type ToolUpdateIn struct {
	ToolNo      string
	Name        string
	Endpoint    string
	ParamSchema string
	Description string
	Sandbox     bool
	Image       string
	SideEffect  bool
}

// ToolDeleteIn 删除入参。
type ToolDeleteIn struct {
	ToolNo string
}

// ToolStatusUpdateIn 启用 / 禁用入参。出参复用 ToolOut。
type ToolStatusUpdateIn struct {
	ToolNo string
	Status string
}
