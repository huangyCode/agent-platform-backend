package enum

// RefType 是 ap_agent_capability.ref_type 的取值：一行绑定指向哪个域的资源。
type RefType string

const (
	RefTypeModel RefType = "model"
	RefTypeTool  RefType = "tool"
	RefTypeMcp   RefType = "mcp"
	RefTypeSkill RefType = "skill"
)

func (t RefType) String() string { return string(t) }
