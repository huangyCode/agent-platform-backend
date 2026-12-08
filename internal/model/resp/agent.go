package resp

// 本文件是 agent 资源的全部 HTTP 出参：共用的 AgentResp、它的嵌套类型 AgentToolResp /
// AgentSkillResp，以及分页别名 AgentPage。

// AgentResp 智能体。Detail / Create / Update / Copy / StatusUpdate 五个操作共用同一个类型——
// 理由见 model/dto/agent.go 里 AgentOut 的注释：前端（agent-platform-frontend）本来就只有
// 一个 Agent 接口，这五个操作在真实契约里返回的就是同一种形状。
//
// Tools/Skills 是解析好的完整信息，不是裸编号——前端不用再自己拉全量工具/技能目录做
// id→对象匹配，见 model/dto/agent.go 里 AgentToolOut/AgentSkillOut 的注释。McpNos
// 还是裸编号：ap_mcp 表没建，没有地方可查，前端仍自己解析。
type AgentResp struct {
	AgentNo      string           `json:"agentNo"`
	Name         string           `json:"name"`
	Description  string           `json:"description"`
	Token        string           `json:"token"`
	SystemPrompt string           `json:"systemPrompt"`
	ModelNo      string           `json:"modelNo"`
	Tools        []AgentToolResp  `json:"tools"`
	McpNos       []string         `json:"mcpNos"`
	Skills       []AgentSkillResp `json:"skills"`
	MultiAgent   bool             `json:"multiAgent"`
	SubAgentNos  []string         `json:"subAgentNos"`
	// ThinkingMode 思考过程开关：disabled / enabled / enabled_visible，见 entity.Agent.ThinkingMode。
	ThinkingMode string `json:"thinkingMode"`
	// PermissionMode 权限模式：auto / ask / readonly。
	PermissionMode string `json:"permissionMode"`
	// ContextMode 上下文模式：full / shadow / compact。
	ContextMode string `json:"contextMode"`
	Status      string `json:"status"`
	CreatedBy   string `json:"createdBy"`
	CreatedAt   string `json:"createdAt"`
}

// AgentToolResp 智能体绑定的一个工具，展示用。只作为 AgentResp.Tools 的元素类型出现。
type AgentToolResp struct {
	ToolNo      string `json:"toolNo"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Endpoint    string `json:"endpoint"`
	Sandbox     bool   `json:"sandbox"`
	Status      string `json:"status"`
}

// AgentSkillResp 智能体绑定的一个技能，展示用。version 是绑定锁定的版本，
// latestVersion 是该编号当前最新版本；requires 是这个技能自己依赖的工具/MCP。
// 只作为 AgentResp.Skills 的元素类型出现。
type AgentSkillResp struct {
	SkillNo       string                 `json:"skillNo"`
	Version       string                 `json:"version"`
	Name          string                 `json:"name"`
	Description   string                 `json:"description"`
	Status        string                 `json:"status"`
	LatestVersion string                 `json:"latestVersion"`
	Requires      []SkillRequirementResp `json:"requires"`
}

// AgentPage 分页后的智能体列表。列表行就是 AgentResp——前端的列表页和详情页
// 本来就渲染同一个 Agent 对象，见上面 AgentResp 的注释。
type AgentPage = PageResp[AgentResp]
