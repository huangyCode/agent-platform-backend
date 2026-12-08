package convert

import (
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/dto"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/util/bean"
)

// 本文件是 skill 资源的全部层间转换。开头是出参方向的两个函数：ToSkillResp（Detail /
// Create / Update / StatusUpdate 共用）与 ToSkillRespList（Page / EnabledList 两个
// 列表接口共用）；其后按接口注册顺序排列入参方向的转换。
//
// Requires 字段全程靠 bean 的递归拷贝：req.SkillRequirementReq ↔ dto.SkillRequirementIn、
// dto.SkillRequirementOut ↔ resp.SkillRequirementResp 字段名两两相同（RefType/RefNo[/RefName]），
// bean.go 文档里"双方都是结构体/切片则递归"这条覆盖了整个 []T 字段，不用手写循环转换。

// ToSkillResp dto.SkillOut → resp.SkillResp。CreatedAt 的 time.Time → string 由
// convert/bean.go 里注册的转换器负责。
func ToSkillResp(out dto.SkillOut) resp.SkillResp {
	return bean.New[resp.SkillResp](out)
}

// ToSkillRespList 逐行转换。分页列表和「可用技能清单」两个接口都用它，理由同 ToToolRespList。
func ToSkillRespList(items []dto.SkillOut) []resp.SkillResp {
	return bean.List[resp.SkillResp](items)
}

// ToSkillPageIn 全部字段同名（PageNum/PageSize 从内嵌的 PageQueryReq 拉平过来）。
func ToSkillPageIn(r req.SkillPageReq) dto.SkillPageIn {
	return bean.New[dto.SkillPageIn](r)
}

// ToSkillPageCondition dto → mapper 的查询条件。条件也必须走 convert，理由见 ToToolPageCondition。
func ToSkillPageCondition(in dto.SkillPageIn) mapper.SkillPageCondition {
	return bean.New[mapper.SkillPageCondition](in)
}

func ToSkillDetailIn(r req.SkillDetailReq) dto.SkillDetailIn {
	return dto.SkillDetailIn{SkillNo: r.No}
}

func ToSkillContentIn(r req.SkillContentReq) dto.SkillContentIn {
	return dto.SkillContentIn{SkillNo: r.No}
}

func ToSkillContentResp(out dto.SkillContentOut) resp.SkillContentResp {
	return bean.New[resp.SkillContentResp](out)
}

func ToSkillCreateIn(r req.SkillCreateReq) dto.SkillCreateIn {
	return bean.New[dto.SkillCreateIn](r, func(in *dto.SkillCreateIn) {
		in.CreatedBy = enum.SystemUser
	})
}

// ToSkillUpdateIn 除 SkillNo 外全部同名直拷：req 里叫 No（路径参数），dto 里叫 SkillNo。
func ToSkillUpdateIn(r req.SkillUpdateReq) dto.SkillUpdateIn {
	return bean.New[dto.SkillUpdateIn](r, func(in *dto.SkillUpdateIn) {
		in.SkillNo = r.No
	})
}

func ToSkillDeleteIn(r req.SkillDeleteReq) dto.SkillDeleteIn {
	return dto.SkillDeleteIn{SkillNo: r.No}
}

func ToSkillStatusUpdateIn(r req.SkillStatusUpdateReq) dto.SkillStatusUpdateIn {
	return dto.SkillStatusUpdateIn{SkillNo: r.No, Status: r.Status}
}
