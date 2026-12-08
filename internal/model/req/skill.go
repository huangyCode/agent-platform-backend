package req

// 本文件是 skill 资源的全部 HTTP 入参，按接口注册顺序排列：
// Page / Detail / Content / Create / Update / Delete / StatusUpdate。
//
// 少一个 EnabledList（GET /skill/enabled）不是漏写：它没有请求参数，注册时用的是
// commonapi.Data，没有对应的 Req 类型。

// SkillPageReq 技能列表分页。
type SkillPageReq struct {
	PageQueryReq
	Search string `form:"search"`
	Status string `form:"status" binding:"omitempty,oneof=enabled disabled"`
}

// SkillDetailReq 技能详情。路径参数是技能编号，不是自增 id——查到的是该编号下
// 最新的版本，理由见 service/skill.go 的模块级注释。
type SkillDetailReq struct {
	No string `uri:"no" binding:"required"`
}

// SkillContentReq 取 SKILL.md 正文。运行时的 read_skill 工具最终打的也是这个接口，
// 单独拆出来是因为 content 可能很大（mediumtext），列表页不该背着它。
type SkillContentReq struct {
	No string `uri:"no" binding:"required"`
}

// SkillRequirementReq 依赖的一个工具/MCP。ref_no 不是名字——必须是已注册资源的业务
// 编号，前端是一个结构化多选框（选工具/选 MCP），不是自由文本，理由见
// sql/20260825/02-ap_skill依赖拆关联表.sql 的迁移说明。
type SkillRequirementReq struct {
	RefType string `json:"refType" binding:"required,oneof=tool mcp"`
	RefNo   string `json:"refNo" binding:"required,max=64"`
}

// SkillCreateReq 新建技能（全新技能编号，第一个版本）。
//
// Name / Description 不是随便填的：必须和 Content 里 frontmatter 的 name/description
// 一致（前端表单本身就是从 content 解析回填的，这里的校验防的是绕过前端的调用方），
// 校验逻辑见 service/skill.go 的 validateFrontmatter。
type SkillCreateReq struct {
	Name        string                `json:"name" binding:"required,max=191"`
	Description string                `json:"description" binding:"required,max=512"`
	Version     string                `json:"version" binding:"required,max=32"`
	Content     string                `json:"content" binding:"required"`
	Requires    []SkillRequirementReq `json:"requires"`
	HasScripts  bool                  `json:"hasScripts"`
	// Enforcement 执行纪律：optional=模型自主判断是否 read_skill（默认）/
	// required=清单升格为"必须先取规程"。空串按 optional 落库。
	Enforcement string `json:"enforcement" binding:"omitempty,oneof=optional required"`
}

// SkillUpdateReq 编辑技能。
//
// **Version 是否等于当前最新版本，决定这次提交是"改当前版本"还是"发布新版本"**：
//   - 等于：原地更新这一行（name/description/content/hasScripts/依赖清单）
//   - 不等于：插入一整行新记录，旧版本原样保留、已绑定它的智能体不受影响；
//     新版本号如果和该技能编号下任何一个历史版本重复，回 409
//
// 详见 service/skill.go 的 SkillUpdate。没有 CreatedBy：创建人不随编辑变化，
// 发布新版本时沿用技能首次创建的那个。
type SkillUpdateReq struct {
	No          string                `uri:"no" binding:"required"`
	Name        string                `json:"name" binding:"required,max=191"`
	Description string                `json:"description" binding:"required,max=512"`
	Version     string                `json:"version" binding:"required,max=32"`
	Content     string                `json:"content" binding:"required"`
	Requires    []SkillRequirementReq `json:"requires"`
	HasScripts  bool                  `json:"hasScripts"`
	Enforcement string                `json:"enforcement" binding:"omitempty,oneof=optional required"`
}

// SkillDeleteReq 删除技能。**删的是这个编号下的全部版本**，不是某一个版本，
// 理由见 service/skill.go。
type SkillDeleteReq struct {
	No string `uri:"no" binding:"required"`
}

// SkillStatusUpdateReq 启用 / 禁用技能。只切最新版本那一行的状态，
// 历史版本的状态目前网关用不上（取"该编号下最新的已启用版本"）。
type SkillStatusUpdateReq struct {
	No     string `uri:"no" binding:"required"`
	Status string `json:"status" binding:"required,oneof=enabled disabled"`
}
