package dto

import "time"

// 本文件是 skill 资源的全部 service 出入参。开头是各操作共用的 SkillOut，其后按接口
// 注册顺序排列各操作的 In：Page / Detail / Content / Create / Update / Delete /
// StatusUpdate，In 与它专属的 Out 相邻。
//
// 少一个 EnabledList（GET /skill/enabled）不是漏写：它没有请求参数，也没有自己的出参
// 结构体——service 直接返回 []SkillOut。

// SkillRequirementIn 依赖的一个工具/MCP，创建/编辑技能时的入参。
type SkillRequirementIn struct {
	RefType string
	RefNo   string
}

// SkillRequirementOut 依赖的一个工具/MCP，展示用。
//
// RefName 是解析出来的展示名（ref_type=tool 时查 ap_tool.name），不是数据库里存的
// 东西——ref_no 对着列表页的人没有意义，界面要看的是名字。ref_type=mcp 时 RefName
// 留空：ap_mcp 表还没建，没有名字可查，前端兜底显示 RefNo。
type SkillRequirementOut struct {
	RefType string
	RefNo   string
	RefName string
}

// SkillOut 技能的完整状态，Detail / Create / Update / StatusUpdate 四个操作共用。
// 理由同 ToolOut：前端（src/service/skill.ts）只声明了一个 Skill 接口。
type SkillOut struct {
	SkillNo     string
	Name        string
	Description string
	Version     string
	Content     string
	Requires    []SkillRequirementOut
	HasScripts  bool
	Enforcement string
	Status      string
	CreatedBy   string
	CreatedAt   time.Time
}

// SkillPageIn 技能分页入参。
type SkillPageIn struct {
	Search   string
	Status   string
	PageNum  int
	PageSize int
}

// SkillPageOut 分页出参。
type SkillPageOut struct {
	Items []SkillOut
	Total int64
}

// SkillDetailIn 详情入参。
type SkillDetailIn struct {
	SkillNo string
}

// SkillContentIn 取正文入参。
type SkillContentIn struct {
	SkillNo string
}

// SkillContentOut 正文出参，只有 content 一个字段——这个接口存在的意义就是不背着
// 别的字段，理由见 req.SkillContentReq。
type SkillContentOut struct {
	Content string
}

// SkillCreateIn 新建入参。
type SkillCreateIn struct {
	Name        string
	Description string
	Version     string
	Content     string
	Requires    []SkillRequirementIn
	HasScripts  bool
	Enforcement string
	CreatedBy   string
}

// SkillUpdateIn 编辑入参。出参复用 SkillOut。版本语义见 req.SkillUpdateReq。
type SkillUpdateIn struct {
	SkillNo     string
	Name        string
	Description string
	Version     string
	Content     string
	Requires    []SkillRequirementIn
	HasScripts  bool
	Enforcement string
}

// SkillDeleteIn 删除入参。
type SkillDeleteIn struct {
	SkillNo string
}

// SkillStatusUpdateIn 启用 / 禁用入参。出参复用 SkillOut。
type SkillStatusUpdateIn struct {
	SkillNo string
	Status  string
}
