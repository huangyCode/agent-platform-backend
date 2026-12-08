package req

// 本文件是 tool 资源的全部 HTTP 入参，按接口注册顺序排列：
// Page / Detail / Create / Update / Delete / StatusUpdate。
// ToolPageReq 工具列表分页。
type ToolPageReq struct {
	PageQueryReq
	Search string `form:"search"`
	Status string `form:"status" binding:"omitempty,oneof=enabled disabled"`
}

// ToolDetailReq 工具详情。路径参数是业务编号，不是自增 id。
type ToolDetailReq struct {
	No string `uri:"no" binding:"required"`
}

// ToolCreateReq 新建工具，对齐前端的 ToolInput（src/service/tool.ts）。建出来默认可用。

type ToolCreateReq struct {
	Name        string `json:"name" binding:"required,max=64"`
	Endpoint    string `json:"endpoint" binding:"required,max=512"`
	ParamSchema string `json:"paramSchema"`
	Description string `json:"description" binding:"max=500"`
	Sandbox     bool   `json:"sandbox"`
	Image       string `json:"image" binding:"max=512"`
	// SideEffect 会不会修改外部数据（写库/发券/扣款/发消息）。决定重试、幂等键、确认与只读过滤。
	SideEffect bool `json:"sideEffect"`
}

// ToolUpdateReq 编辑工具。**原地生效**，改完立刻就是网关下次编译时看到的样子。
// 没有 CreatedBy：创建人不随编辑变化。
type ToolUpdateReq struct {
	No          string `uri:"no" binding:"required"`
	Name        string `json:"name" binding:"required,max=64"`
	Endpoint    string `json:"endpoint" binding:"required,max=512"`
	ParamSchema string `json:"paramSchema"`
	Description string `json:"description" binding:"max=500"`
	Sandbox     bool   `json:"sandbox"`
	Image       string `json:"image" binding:"max=512"`
	// SideEffect 会不会修改外部数据（写库/发券/扣款/发消息）。决定重试、幂等键、确认与只读过滤。
	SideEffect bool `json:"sideEffect"`
}

// ToolDeleteReq 删除工具。
type ToolDeleteReq struct {
	No string `uri:"no" binding:"required"`
}

// ToolStatusUpdateReq 启用 / 禁用工具。
type ToolStatusUpdateReq struct {
	No     string `uri:"no" binding:"required"`
	Status string `json:"status" binding:"required,oneof=enabled disabled"`
}
