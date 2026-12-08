package req

// 本文件是 agent 资源的全部 HTTP 入参，按接口注册顺序排列：
// Page / Detail / Create / Update / Delete / StatusUpdate / Copy，最后是只作为字段
// 出现的嵌套类型 AgentSkillReq。

// AgentPageReq 智能体列表分页。
type AgentPageReq struct {
	PageQueryReq
	Search string `form:"search"`
	Status string `form:"status" binding:"omitempty,oneof=running stopped"`
}

// AgentDetailReq 智能体详情。路径参数是业务编号，不是自增 id。
type AgentDetailReq struct {
	No string `uri:"no" binding:"required"`
}

// AgentCreateReq 新建智能体，对齐前端的 AgentInput。建出来默认是 running——
// 智能体一建好就该能被网关调用，不需要额外的"发布"步骤。
//
// ⚠ CreatedBy **是临时字段**：本项目目前不做鉴权，正常情况下"是谁创建的"应该从登录态取，
// 不该让调用方自己声明。等 console 的 user 服务接进来，这个字段要删掉，改成 biz 从
// auth.CurrentUser(c) 派生，见 internal/api/agentplatform/agent_api.go 的注释。
type AgentCreateReq struct {
	Name         string          `json:"name" binding:"required,max=64"`
	Description  string          `json:"description" binding:"max=255"`
	SystemPrompt string          `json:"systemPrompt"`
	ModelNo      string          `json:"modelNo"`
	ToolNos      []string        `json:"toolNos"`
	McpNos       []string        `json:"mcpNos"`
	Skills       []AgentSkillReq `json:"skills"`
	MultiAgent   bool            `json:"multiAgent"`
	SubAgentNos  []string        `json:"subAgentNos"`
	// ThinkingMode 思考过程开关，枚举见 entity.Agent.ThinkingMode。不传视同 disabled。
	ThinkingMode string `json:"thinkingMode" binding:"omitempty,oneof=disabled enabled enabled_visible"`
	// PermissionMode 权限模式：auto / ask / readonly，不传视同 auto。
	PermissionMode string `json:"permissionMode" binding:"omitempty,oneof=auto ask readonly"`
	// ContextMode 上下文模式：full / shadow / compact，不传视同 shadow。
	ContextMode string `json:"contextMode" binding:"omitempty,oneof=full shadow compact"`
	CreatedBy   string `json:"createdBy" binding:"required"`
}

// AgentUpdateReq 编辑智能体，对齐前端的 AgentInput。No 取自路径。
//
// **不含 Token / Status**：Token 创建后不可改，前端表单里也不出现这个字段；
// Status 走专门的 AgentStatusUpdateReq（POST /agent/:no/status），不跟其它字段混在一次
// PUT 里——开关智能体和改配置是两件语义不同的操作，混在一起会让"我只是想停一下"
// 变成一次要带上全部字段的大请求。
type AgentUpdateReq struct {
	No           string          `uri:"no" binding:"required"`
	Name         string          `json:"name" binding:"required,max=64"`
	Description  string          `json:"description" binding:"max=255"`
	SystemPrompt string          `json:"systemPrompt"`
	ModelNo      string          `json:"modelNo"`
	ToolNos      []string        `json:"toolNos"`
	McpNos       []string        `json:"mcpNos"`
	Skills       []AgentSkillReq `json:"skills"`
	MultiAgent   bool            `json:"multiAgent"`
	SubAgentNos  []string        `json:"subAgentNos"`
	// ThinkingMode 思考过程开关，枚举见 entity.Agent.ThinkingMode。PUT 是完整表示，
	// 不传视同 disabled——跟其它字段"没带就是清空"的语义一致。
	ThinkingMode string `json:"thinkingMode" binding:"omitempty,oneof=disabled enabled enabled_visible"`
	// PermissionMode 权限模式：auto / ask / readonly，不传视同 auto。
	PermissionMode string `json:"permissionMode" binding:"omitempty,oneof=auto ask readonly"`
	// ContextMode 上下文模式：full / shadow / compact，不传视同 shadow。
	ContextMode string `json:"contextMode" binding:"omitempty,oneof=full shadow compact"`
}

// AgentDeleteReq 删除智能体。
type AgentDeleteReq struct {
	No string `uri:"no" binding:"required"`
}

// AgentStatusUpdateReq 启动 / 停止智能体。
type AgentStatusUpdateReq struct {
	No     string `uri:"no" binding:"required"`
	Status string `json:"status" binding:"required,oneof=running stopped"`
}

// AgentCopyReq 复制一个智能体，没有请求体——只有路径参数。
//
// 注册时用 commonapi.Query 而不是 Body：这个动作虽然是 POST，但没有 JSON 入参，
// 用 Body 会强迫 gin 去解析一个本该允许为空的请求体（客户端不带 body 时
// ShouldBindJSON 遇到空字节流会报 EOF）。Query 只绑路径参数，不摸 body，天然兼容空请求体。
type AgentCopyReq struct {
	No string `uri:"no" binding:"required"`
}

// AgentSkillReq 智能体绑定的一个技能，选中时锁定版本。只作为 AgentCreateReq /
// AgentUpdateReq 的字段出现，不单独绑定请求。
type AgentSkillReq struct {
	SkillNo string `json:"skillNo" binding:"required"`
	Version string `json:"version" binding:"required"`
}
