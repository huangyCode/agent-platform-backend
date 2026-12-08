package entity

import "time"

// Agent 智能体，对应表 ap_agent。绑定关系（工具/MCP/技能）不存 JSON 列，拆到关联表
// ap_agent_capability，见 AgentCapability。**不进 AutoMigrate**：表结构以
//
// 没有草稿/发布/版本这套东西：智能体一建好就是可调用的，生命周期只有 running/stopped
// 两态，改配置直接原地生效，不需要发布出新版本。
//
// ⚠ Multi-Agent（multiAgent / subAgentNos）暂不落库，见 service/agent.go 的模块级注释。
type Agent struct {
	ID uint `gorm:"primaryKey"`

	AgentNo     string `gorm:"column:agent_no"`
	Name        string
	Description string

	// Token 网关鉴权凭证，创建时生成，**不可改**——改了会让所有已经拿到这个凭证的调用方
	// 失效且没有任何提示，前端也没有"改凭证"这个操作。生成走 util/token（crypto/rand），
	// 不是 util/generateNoUtil（math/rand）——这是秘密凭证，可预测性在这里是真正的安全问题。
	Token string

	SystemPrompt string `gorm:"column:system_prompt"`
	// ModelNo 默认模型编号，空串 = 跟随平台默认模型。
	ModelNo string `gorm:"column:model_no"`

	// Status running / stopped。
	Status string

	// ThinkingMode 思考过程（思维链）开关，智能体级配置，三个枚举：
	//   disabled        = 关闭（缺省）
	//   enabled         = 开启不展示（模型开思考，但过程不回给调用方）
	//   enabled_visible = 开启并展示（思考过程随流下发）
	ThinkingMode string `gorm:"column:thinking_mode"`
	// PermissionMode 权限模式（二期 B5）：auto=直接执行；ask=有副作用的工具先停下等用户确认；
	// readonly=有副作用的工具不进模型的工具清单。列见 sql/20261208/01。
	PermissionMode string `gorm:"column:permission_mode"`
	// ContextMode 上下文模式（二期 P2）：full=全量；shadow=影子对比（真发全量）；compact=压缩。
	ContextMode string `gorm:"column:context_mode"`

	CreatedBy string `gorm:"column:created_by"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Agent) TableName() string { return "ap_agent" }

// AgentSkill 智能体绑定的一个技能，锁定在选中时的版本——技能目录之后升级新版本，
// 不会悄悄影响已经在跑的智能体。纯粹是 dto/entity 之间搬运用的值类型，不对应任何表：
// 落库时展开成 AgentCapability 的一行（ref_type=skill, ref_no=SkillNo, version=Version）。
type AgentSkill struct {
	SkillNo string
	Version string
}

// AgentCapability 智能体-能力绑定关系，对应表 ap_agent_capability。
// ref_type 取值：model / tool / mcp / skill；ref_no 是对应域的业务编号。
//
// Version 只有 ref_type=skill 时有意义：绑定锁定的技能版本；其余 ref_type 留空串。
// 空串也是历史遗留行的状态（这一列是后加的，见 sql/20260825/02-ap_agent_capability
// 加version列.sql）——网关（service/gateway.go 的 buildSkills）把空串当"没锁版本，
// 取该编号下最新启用版"处理，新绑定不会再产生空串。
type AgentCapability struct {
	ID uint `gorm:"primaryKey"`

	AgentNo   string `gorm:"column:agent_no"`
	RefType   string `gorm:"column:ref_type"`
	RefNo     string `gorm:"column:ref_no"`
	Version   string `gorm:"column:version"`
	CreatedAt time.Time
}

func (AgentCapability) TableName() string { return "ap_agent_capability" }
