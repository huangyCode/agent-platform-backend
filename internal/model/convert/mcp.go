package convert

import (
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/dto"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/util/bean"
)

// 本文件是 mcp 资源的全部层间转换。开头是出参方向的两个函数：ToMcpResp（Detail /
// Create / Update / StatusUpdate / Probe 共用）与 ToMcpRespList（Page / EnabledList
// 两个列表接口共用）；其后按接口注册顺序排列入参方向的转换：
// Page / Detail / Create / Update / Delete / StatusUpdate / Probe。

// ToMcpResp dto.McpOut → resp.McpResp。字段全部同名直拷，两个时间字段
// （time.Time / *time.Time → string）由 convert/bean.go 里注册的转换器负责。
//
// Tools 显式走 bean.List 而不是交给 copier 递归：**要的是 []（空数组）不是 null**——
// 前端 config.tsx 直接读 m.tools.length，拿到 null 就是运行时报错。
func ToMcpResp(out dto.McpOut) resp.McpResp {
	return bean.New[resp.McpResp](out, func(r *resp.McpResp) {
		r.Tools = bean.List[resp.McpToolResp](out.Tools)
	})
}

// ToMcpRespList 逐行转换。分页列表和「可用 MCP 清单」两个接口都用它——
// 它们返回的是同一种行，理由同 ToToolRespList。
func ToMcpRespList(items []dto.McpOut) []resp.McpResp {
	out := make([]resp.McpResp, len(items))
	for i, item := range items {
		out[i] = ToMcpResp(item)
	}
	return out
}

// ToMcpPageIn 全部字段同名（PageNum/PageSize 从内嵌的 PageQueryReq 拉平过来）。
func ToMcpPageIn(r req.McpPageReq) dto.McpPageIn {
	return bean.New[dto.McpPageIn](r)
}

// ToMcpPageCondition dto → mapper 的查询条件。条件也必须走 convert，理由见 ToToolPageCondition。
func ToMcpPageCondition(in dto.McpPageIn) mapper.McpPageCondition {
	return bean.New[mapper.McpPageCondition](in)
}

func ToMcpDetailIn(r req.McpDetailReq) dto.McpDetailIn {
	return dto.McpDetailIn{McpNo: r.No}
}

func ToMcpCreateIn(r req.McpCreateReq) dto.McpCreateIn {
	return bean.New[dto.McpCreateIn](r, func(in *dto.McpCreateIn) {
		in.CreatedBy = enum.SystemUser
	})
}

// ToMcpUpdateIn 除 McpNo 外全部同名直拷：req 里叫 No（路径参数），dto 里叫 McpNo。
func ToMcpUpdateIn(r req.McpUpdateReq) dto.McpUpdateIn {
	return bean.New[dto.McpUpdateIn](r, func(in *dto.McpUpdateIn) {
		in.McpNo = r.No
	})
}

func ToMcpDeleteIn(r req.McpDeleteReq) dto.McpDeleteIn {
	return dto.McpDeleteIn{McpNo: r.No}
}

func ToMcpStatusUpdateIn(r req.McpStatusUpdateReq) dto.McpStatusUpdateIn {
	return dto.McpStatusUpdateIn{McpNo: r.No, Status: r.Status}
}

func ToMcpProbeIn(r req.McpProbeReq) dto.McpProbeIn {
	return dto.McpProbeIn{McpNo: r.No}
}
