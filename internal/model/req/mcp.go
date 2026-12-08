package req

// 本文件是 mcp 资源的全部 HTTP 入参，按接口注册顺序排列：
// Page / Detail / Create / Update / Delete / StatusUpdate / Probe。

// McpPageReq MCP 列表分页。
type McpPageReq struct {
	PageQueryReq
	Search string `form:"search"`
	Status string `form:"status" binding:"omitempty,oneof=enabled disabled"`
}

// McpDetailReq MCP 详情。路径参数是业务编号，不是自增 id。
type McpDetailReq struct {
	No string `uri:"no" binding:"required"`
}

// McpCreateReq 新建 MCP，对齐前端的 McpInput（src/service/mcp.ts）。建出来默认可用。
//
// **没有 tools 字段**：工具清单不是人填的，只能靠探测（POST /mcp/:no/probe）写入。
// 前端表单里那一块也是只读展示，见 McpFormDialog.tsx。
type McpCreateReq struct {
	Name        string `json:"name" binding:"required,max=64"`
	Endpoint    string `json:"endpoint" binding:"required,max=512"`
	ParamSchema string `json:"paramSchema"`
	Description string `json:"description" binding:"max=255"`
	Sandbox     bool   `json:"sandbox"`
	Image       string `json:"image" binding:"required,max=512"`
}

// McpUpdateReq 编辑 MCP。**原地生效**，改完立刻就是网关下次编译时看到的样子。
// 没有 CreatedBy：创建人不随编辑变化。没有 tools：同 McpCreateReq。
type McpUpdateReq struct {
	No          string `uri:"no" binding:"required"`
	Name        string `json:"name" binding:"required,max=64"`
	Endpoint    string `json:"endpoint" binding:"required,max=512"`
	ParamSchema string `json:"paramSchema"`
	Description string `json:"description" binding:"max=255"`
	Sandbox     bool   `json:"sandbox"`
	Image       string `json:"image" binding:"required,max=512"`
}

// McpDeleteReq 删除 MCP。
type McpDeleteReq struct {
	No string `uri:"no" binding:"required"`
}

// McpStatusUpdateReq 启用 / 禁用 MCP。
type McpStatusUpdateReq struct {
	No     string `uri:"no" binding:"required"`
	Status string `json:"status" binding:"required,oneof=enabled disabled"`
}

// McpProbeReq 重新探测工具清单。只有路径参数，没有请求体——探测用的连接信息全在库里。
type McpProbeReq struct {
	No string `uri:"no" binding:"required"`
}
