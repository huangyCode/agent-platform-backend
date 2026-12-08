package resp

// 本文件是 skill 资源的全部 HTTP 出参：共用的 SkillResp、依赖行 SkillRequirementResp、
// 分页别名 SkillPage、正文单独返回的 SkillContentResp。

// SkillRequirementResp 依赖的一个工具/MCP。refName 是解析出来的展示名，
// 见 dto.SkillRequirementOut 的注释。
type SkillRequirementResp struct {
	RefType string `json:"refType"`
	RefNo   string `json:"refNo"`
	RefName string `json:"refName"`
}

// SkillResp 技能。Detail / Create / Update / StatusUpdate 以及列表行共用同一个类型——
// 理由见 model/dto/skill.go 里 SkillOut 的注释。
type SkillResp struct {
	SkillNo     string                 `json:"skillNo"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Version     string                 `json:"version"`
	Content     string                 `json:"content"`
	Requires    []SkillRequirementResp `json:"requires"`
	HasScripts  bool                   `json:"hasScripts"`
	Enforcement string                 `json:"enforcement"`
	Status      string                 `json:"status"`
	CreatedBy   string                 `json:"createdBy"`
	CreatedAt   string                 `json:"createdAt"`
}

// SkillPage 分页后的技能列表。列表行就是 SkillResp，见上面的注释。
type SkillPage = PageResp[SkillResp]

// SkillContentResp 只取正文，见 req.SkillContentReq 的注释。
type SkillContentResp struct {
	Content string `json:"content"`
}
