package convert

import (
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/dto"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/util/bean"
)

// 本文件是 tool 资源的全部层间转换。开头是出参方向的两个函数：ToToolResp（Detail /
// Create / Update / StatusUpdate 四个操作共用）与 ToToolRespList（Page / EnabledList
// 两个列表接口共用）；其后按接口注册顺序排列入参方向的转换：
// Page / Detail / Create / Update / Delete / StatusUpdate。
// ToToolResp dto.ToolOut → resp.ToolResp。字段全部同名直拷，
// CreatedAt 的 time.Time → string 由 convert/bean.go 里注册的转换器负责。
func ToToolResp(out dto.ToolOut) resp.ToolResp {
	return bean.New[resp.ToolResp](out)
}

// ToToolRespList 逐行转换。分页列表和「可用工具清单」两个接口都用它——
// 它们返回的是同一种行，没必要各写一个。名字里不带 Page，就是因为工具有这两个入口；
// agent 那边只有分页一个入口，所以那边的函数叫 ToAgentPageResp。
func ToToolRespList(items []dto.ToolOut) []resp.ToolResp {
	return bean.List[resp.ToolResp](items)
}

// ToToolPageIn 全部字段同名（PageNum/PageSize 从内嵌的 PageQueryReq 拉平过来）。
func ToToolPageIn(r req.ToolPageReq) dto.ToolPageIn {
	return bean.New[dto.ToolPageIn](r)
}

// ToToolPageCondition dto → mapper 的查询条件。
//
// **条件也必须走 convert**：调用处堆 mapper.ToolPageCondition{...} 字面量，等条件长到
// 十几个 service 就没法读了，而且字段写反编译器不吭声。
func ToToolPageCondition(in dto.ToolPageIn) mapper.ToolPageCondition {
	return bean.New[mapper.ToolPageCondition](in)
}

func ToToolDetailIn(r req.ToolDetailReq) dto.ToolDetailIn {
	return dto.ToolDetailIn{ToolNo: r.No}
}

func ToToolCreateIn(r req.ToolCreateReq) dto.ToolCreateIn {
	return bean.New[dto.ToolCreateIn](r, func(in *dto.ToolCreateIn) {
		in.CreatedBy = enum.SystemUser
	})
}

// ToToolUpdateIn 除 ToolNo 外全部同名直拷：req 里叫 No（路径参数），dto 里叫 ToolNo。
func ToToolUpdateIn(r req.ToolUpdateReq) dto.ToolUpdateIn {
	return bean.New[dto.ToolUpdateIn](r, func(in *dto.ToolUpdateIn) {
		in.ToolNo = r.No
	})
}

func ToToolDeleteIn(r req.ToolDeleteReq) dto.ToolDeleteIn {
	return dto.ToolDeleteIn{ToolNo: r.No}
}

func ToToolStatusUpdateIn(r req.ToolStatusUpdateReq) dto.ToolStatusUpdateIn {
	return dto.ToolStatusUpdateIn{ToolNo: r.No, Status: r.Status}
}
