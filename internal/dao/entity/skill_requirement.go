package entity

import "time"

// SkillRequirement 技能依赖的工具/MCP，对应表 ap_skill_requirement——表结构以
// sql/20260825/02-ap_skill依赖拆关联表.sql（能力层负责人）为准，**不进 AutoMigrate**。
//
// 一行 = 某个技能版本依赖的一个工具/MCP。(SkillNo, Version) 对应 ap_skill 的
// 复合唯一键，不是外键——本项目不建外键约束，一致性靠 service 层维护。
type SkillRequirement struct {
	ID uint `gorm:"primaryKey"`

	SkillNo string `gorm:"column:skill_no"`
	Version string

	// RefType tool / mcp，取值见 enum.RefType。
	RefType string `gorm:"column:ref_type"`
	// RefNo 依赖的工具/MCP 编号：ref_type=tool 时是 ap_tool.tool_no；
	// ref_type=mcp 时是（未来的）ap_mcp.mcp_no，目前该表还没建，无法校验存在性。
	RefNo string `gorm:"column:ref_no"`

	CreatedAt time.Time
}

func (SkillRequirement) TableName() string { return "ap_skill_requirement" }
