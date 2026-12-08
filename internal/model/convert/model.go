package convert

import (
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/dto"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/util/bean"
)

// 本文件是 model 资源的全部层间转换。开头是出参方向的两个函数：ToModelResp（Detail /
// Create / Update / StatusUpdate / SetDefault 共用）与 ToModelRespList（Page /
// EnabledList 两个列表接口共用）；其后按接口注册顺序排列入参方向的转换。
//
// 入参方向少一个 EnabledList（GET /model/enabled）：它没有请求参数，注册时用的是
// commonapi.Data，req / dto 里都没有它的类型，所以只在上面的出参方向出现。

// ToModelResp dto.ModelOut → resp.ModelResp。字段全部同名直拷，
// CreatedAt 的 time.Time → string 由 convert/bean.go 里注册的转换器负责。
//
// 密钥不需要在这里特殊处理：dto.ModelOut 里根本没有明文字段，掩码在 service 就做好了。
func ToModelResp(out dto.ModelOut) resp.ModelResp {
	return bean.New[resp.ModelResp](out)
}

// ToModelRespList 逐行转换。分页列表和「可用模型清单」两个接口都用它——
// 它们返回的是同一种行。名字里不带 Page 的理由同 ToToolRespList。
func ToModelRespList(items []dto.ModelOut) []resp.ModelResp {
	return bean.List[resp.ModelResp](items)
}

// ToModelPageIn 全部字段同名（PageNum/PageSize 从内嵌的 PageQueryReq 拉平过来）。
func ToModelPageIn(r req.ModelPageReq) dto.ModelPageIn {
	return bean.New[dto.ModelPageIn](r)
}

// ToModelPageCondition dto → mapper 的查询条件。条件也必须走 convert，理由见
// ToToolPageCondition。
func ToModelPageCondition(in dto.ModelPageIn) mapper.ModelPageCondition {
	return bean.New[mapper.ModelPageCondition](in)
}

func ToModelDetailIn(r req.ModelDetailReq) dto.ModelDetailIn {
	return dto.ModelDetailIn{ModelNo: r.No}
}

func ToModelCreateIn(r req.ModelCreateReq) dto.ModelCreateIn {
	return bean.New[dto.ModelCreateIn](r, func(in *dto.ModelCreateIn) {
		in.CreatedBy = enum.SystemUser
	})
}

// ToModelUpdateIn 除 ModelNo 外全部同名直拷：req 里叫 No（路径参数），dto 里叫 ModelNo。
func ToModelUpdateIn(r req.ModelUpdateReq) dto.ModelUpdateIn {
	return bean.New[dto.ModelUpdateIn](r, func(in *dto.ModelUpdateIn) {
		in.ModelNo = r.No
	})
}

func ToModelDeleteIn(r req.ModelDeleteReq) dto.ModelDeleteIn {
	return dto.ModelDeleteIn{ModelNo: r.No}
}

func ToModelStatusUpdateIn(r req.ModelStatusUpdateReq) dto.ModelStatusUpdateIn {
	return dto.ModelStatusUpdateIn{ModelNo: r.No, Status: r.Status}
}

func ToModelSetDefaultIn(r req.ModelSetDefaultReq) dto.ModelSetDefaultIn {
	return dto.ModelSetDefaultIn{ModelNo: r.No}
}
