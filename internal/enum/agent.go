package enum

// AgentStatus 智能体的生命周期状态。**只有两态**：running（在跑，网关会接受它的凭证调用）
// 与 stopped（停了，凭证调用被网关拒绝）。没有草稿/发布/版本——改配置直接原地生效。
type AgentStatus string

const (
	AgentRunning AgentStatus = "running"
	AgentStopped AgentStatus = "stopped"
)

func (s AgentStatus) String() string { return string(s) }
