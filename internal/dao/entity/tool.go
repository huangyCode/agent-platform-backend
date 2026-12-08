package entity

import "time"

// Tool 注册工具，对应表 ap_tool——表结构以 sql/init/01-建表.sql（能力层负责人）为准，
// **不进 AutoMigrate**。
//
// side_effect 列二期 B1 补上（sql/20261208/01）：sandbox 是「在哪跑」，sideEffect 是「会不会改外部状态」，
// worker 靠后者做幂等键/不重试/审批/只读过滤。
type Tool struct {
	ID uint `gorm:"primaryKey"`

	ToolNo string `gorm:"column:tool_no"`
	// Name 唯一，就是给模型看的函数名。
	Name     string
	Endpoint string
	// ParamSchema JSON Schema 原文。
	ParamSchema string `gorm:"column:param_schema"`
	Description string

	Sandbox bool
	Image   string

	// SideEffect 会不会修改外部数据。标 true 的工具，其服务端必须按 X-Idempotency-Key 去重。
	SideEffect bool `gorm:"column:side_effect"`
	// ToolType 调用通道，目前只有 http。
	ToolType string `gorm:"column:tool_type"`

	// Status enabled / disabled。
	Status string

	CreatedBy string `gorm:"column:created_by"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Tool) TableName() string { return "ap_tool" }
