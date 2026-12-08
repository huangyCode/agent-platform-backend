package enum

// RunnableStatus 注册类资源的启停状态：工具 / 模型 / 技能 / MCP 共用这一套。
//
// 与 AgentStatus 的 running/stopped **不是一回事**：那个说的是"智能体在不在跑"，
// 这个说的是"这项能力允不允许被绑定、被网关注入"。禁用只影响下一次请求的编译结果，
// 在途会话不受影响（对齐前端 src/constant/status.ts 的 RunnableStatus）。
type RunnableStatus string

const (
	RunnableEnabled  RunnableStatus = "enabled"
	RunnableDisabled RunnableStatus = "disabled"
)

func (s RunnableStatus) String() string { return string(s) }
