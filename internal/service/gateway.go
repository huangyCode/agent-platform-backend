package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/resp"
)

// GatewayService 网关执行链路的领域逻辑：把一个智能体的配置编译成 worker 快照。
// 快照字段是 agent-platform-work 仓库 PROTOCOL.md 定死的契约（camelCase），
// examples/snapshot.json 是实测样例——**拼出来的东西和它长得一样即为正确**。
//
// 数据全部读能力层负责人建的 ap_* 表（sql/init/01-建表.sql）：智能体行 + 能力绑定关系表。
//
// ⚠ 一期最小链路暂不做 token 鉴权：调用方用 agent_no 直接指定智能体（见 api/chat.go）。
// 鉴权接入时只改「怎么找到 agent」这一处（按 token 查 ap_agent），编译逻辑不动。
type GatewayService struct {
	gateway *mapper.GatewayMapper
}

func NewGatewayService(gateway *mapper.GatewayMapper) *GatewayService {
	return &GatewayService{gateway: gateway}
}

// Snapshot 及其子结构：与 PROTOCOL.md 的字段表逐一对应，不多不少。
// ToolSpecs / Skills 是契约里的可选字段，协议口径是「不传 = 纯对话」——
// 空时整个字段不出现（omitempty），不下发 null。
type Snapshot struct {
	AgentNo        string        `json:"agentNo"`
	Model          SnapshotModel `json:"model"`
	SystemPrompt   string        `json:"systemPrompt"`
	PermissionMode string        `json:"permissionMode"`
	// Context 上下文组装信息（二期 P2），网关在 chat 链路上填
	Context *ContextSpec `json:"context,omitempty"`
	// AgentContextMode 智能体配置的上下文模式，网关内部用，不发给 worker
	AgentContextMode string         `json:"-"`
	Budgets          Budgets        `json:"budgets"`
	Thinking         ThinkingSpec   `json:"thinking"`
	ToolSpecs        []ToolSpec     `json:"toolSpecs,omitempty"`
	Skills           []SkillContent `json:"skills,omitempty"`
	// Approvals 用户本次请求里确认过的调用 [{approvalKey, tool, args}]，ask 模式下 worker 在
	// 运行开头原样执行（参数与 key 对不上的 worker 不认）。请求级一次性凭证，由 chat 入口搬进来。
	Approvals []ApprovedCall `json:"approvals,omitempty"`
	// Files 本次请求引用到的文件（多模态），worker 据此提供 parse_file 并给工具转发预签名地址。
	Files []Attachment `json:"files,omitempty"`
	// VisionModel 解析图片用的视觉模型（智能体自己的模型不能看图时 parse_file 用它）。
	VisionModel *SnapshotModel `json:"visionModel,omitempty"`
}

// ThinkingSpec 快照里的思考链开关：Enabled=模型是否开思考，Expose=思考过程是否随流下发。
// 取值见 resolveThinking 的三级规则。
type ThinkingSpec struct {
	Enabled bool `json:"enabled"`
	Expose  bool `json:"expose"`
}

type SnapshotModel struct {
	ModelID       string `json:"modelId"`
	BaseURL       string `json:"baseUrl"`
	APIKey        string `json:"apiKey"`
	ContextWindow int    `json:"contextWindow"`
	// SupportsVision 能直接看图：用户图片直接放进消息；不能看的走 parse_file → VisionModel。
	SupportsVision bool `json:"supportsVision,omitempty"`
}

type Budgets struct {
	MaxRounds int `json:"maxRounds"`
}

type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Type        string          `json:"type"`
	Endpoint    string          `json:"endpoint"`
	InputSchema json.RawMessage `json:"inputSchema"`
	SideEffect  bool            `json:"sideEffect"`
}

// SkillContent 快照里的一条技能。正文的下发方式二选一（见 toSkillContent）：
//   - ObjectKey 非空 → 下发提货单（objectKey + sha256 + sizeBytes），Content 置空不下发，
//     worker 凭 key 去对象存储自取、按 sha256 校验；
//   - ObjectKey 为空（还没写过对象存储的老数据）→ 照旧把 Content 全文塞进快照回退。
type SkillContent struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Content     string `json:"content,omitempty"`
	HasScript   bool   `json:"hasScript"`
	ObjectKey   string `json:"objectKey,omitempty"`
	Sha256      string `json:"sha256,omitempty"`
	SizeBytes   int64  `json:"sizeBytes,omitempty"`
	// Enforcement 两处用：网关拼技能清单（required 段 / optional 段的提示词），
	// 以及下发给 worker 做代码守门——required 技能未 read_skill 前拒绝其他工具调用。
	// 只靠提示词约束不住小模型（qwen3:14b 实测会跳过 read_skill 直接调业务工具）。
	Enforcement string `json:"enforcement,omitempty"`
}

// GatewayError 编译失败的业务错误，Code 对齐 OpenAI 错误格式里的 code 字段，
// HTTPStatus 由 api 层直接使用。调用方是 OpenAI 客户端，错误不走 {code,msg,data} 包装。
type GatewayError struct {
	HTTPStatus int
	Code       string
	Message    string
}

func (e *GatewayError) Error() string { return e.Message }

func gwErr(status int, code, msg string) *GatewayError {
	return &GatewayError{HTTPStatus: status, Code: code, Message: msg}
}

// boundAgent 智能体 + 能力绑定拉平后的统一形状，编译逻辑只认它。
// SkillRefs 的 Version 为空串表示"没锁版本，取最新启用版"（迁移前的历史绑定行才会
// 出现，见 entity.AgentCapability 的注释；agent CRUD 切到 ap_* 后新绑定都带真实版本）。
type boundAgent struct {
	AgentNo        string
	SystemPrompt   string
	ModelNo        string
	Status         string
	ThinkingMode   string // 思考链开关，枚举见 entity.Agent.ThinkingMode
	PermissionMode string // 权限模式 auto / ask / readonly
	ContextMode    string // 上下文模式 full / shadow / compact
	ToolNos        []string
	McpNos         []string
	SkillRefs      []entity.AgentSkill
}

// loadAgent 查 ap_agent + 能力绑定关系表（能力层负责人的 CRUD 域已经切到这一套，见
// service/agent.go），查不到返回 (nil, nil)。
func (s *GatewayService) loadAgent(ctx context.Context, agentNo string) (*boundAgent, error) {
	agent, err := s.gateway.FindAgentByNo(ctx, agentNo)
	if err != nil {
		return nil, err
	}
	return s.assembleAgent(ctx, agent)
}

// loadAgentByToken 按调用凭证查智能体（OpenAI 式鉴权），其余与 loadAgent 相同。
func (s *GatewayService) loadAgentByToken(ctx context.Context, token string) (*boundAgent, error) {
	agent, err := s.gateway.FindAgentByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.assembleAgent(ctx, agent)
}

// assembleAgent 智能体行 + 能力绑定拉平成 boundAgent；agent 为 nil 时原样传出 (nil, nil)。
func (s *GatewayService) assembleAgent(ctx context.Context, agent *entity.Agent) (*boundAgent, error) {
	if agent == nil {
		return nil, nil
	}
	caps, err := s.gateway.FindCapabilities(ctx, agent.AgentNo)
	if err != nil {
		return nil, err
	}
	b := &boundAgent{AgentNo: agent.AgentNo, SystemPrompt: agent.SystemPrompt,
		ModelNo: agent.ModelNo, Status: agent.Status, ThinkingMode: agent.ThinkingMode, PermissionMode: agent.PermissionMode,
		ContextMode: agent.ContextMode}
	for _, c := range caps {
		switch c.RefType {
		case enum.RefTypeTool.String():
			b.ToolNos = append(b.ToolNos, c.RefNo)
		case enum.RefTypeMcp.String():
			b.McpNos = append(b.McpNos, c.RefNo)
		case enum.RefTypeSkill.String():
			b.SkillRefs = append(b.SkillRefs, entity.AgentSkill{SkillNo: c.RefNo, Version: c.Version})
			// model：默认模型在 ap_agent.model_no 上，关系表里的忽略
		}
	}
	return b, nil
}

// BuildSnapshot 按 PROTOCOL.md 第 7 节的顺序编译快照：
// 查智能体 → 查能力绑定 → 定模型 → 拼系统提示词（技能清单段）→ 拼工具清单 → 技能随快照。
// requestModel 是请求体里的 model 字段（可空）；requestThinking 是请求体里的
// thinking.type 字段（可空），取值规则见 resolveThinking。
func (s *GatewayService) BuildSnapshot(ctx context.Context, agentNo, requestModel, requestThinking string) (*Snapshot, error) {
	agent, err := s.loadAgent(ctx, agentNo)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, gwErr(401, "agent_not_found", fmt.Sprintf("智能体不存在: %s", agentNo))
	}
	return s.compileSnapshot(ctx, agent, requestModel, requestThinking)
}

// BuildSnapshotByToken 按调用凭证编译快照（OpenAI 式鉴权的入口，编译逻辑与 BuildSnapshot 同一套）。
// 错误码对齐 OpenAI：凭证无效统一回 invalid_api_key，不区分"没这个 token"和"格式不对"，
// 避免给撞库方提供探测信息。
func (s *GatewayService) BuildSnapshotByToken(ctx context.Context, token, requestModel, requestThinking string) (*Snapshot, error) {
	agent, err := s.loadAgentByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, gwErr(401, "invalid_api_key", "无效的调用凭证：请到智能体详情页复制正确的 token")
	}
	return s.compileSnapshot(ctx, agent, requestModel, requestThinking)
}

// compileSnapshot 编译主体：状态校验 → 定模型 → 工具/MCP/技能 → 拼 system。
func (s *GatewayService) compileSnapshot(ctx context.Context, agent *boundAgent, requestModel, requestThinking string) (*Snapshot, error) {
	if agent.Status != "running" {
		return nil, gwErr(403, "agent_stopped", fmt.Sprintf("智能体 %s 处于停止状态", agent.AgentNo))
	}

	model, err := s.resolveModel(ctx, agent, requestModel)
	if err != nil {
		return nil, err
	}

	toolSpecs, err := s.buildToolSpecs(ctx, agent.AgentNo, agent.ToolNos, model)
	if err != nil {
		return nil, err
	}
	mcpSpecs, _, err := s.buildMcpToolSpecs(ctx, agent.AgentNo, agent.McpNos, model, toolSpecs)
	if err != nil {
		return nil, err
	}
	toolSpecs = append(toolSpecs, mcpSpecs...)

	skills, err := s.buildSkills(ctx, agent.AgentNo, agent.SkillRefs)
	if err != nil {
		return nil, err
	}

	return &Snapshot{
		AgentNo: agent.AgentNo,
		Model: SnapshotModel{
			ModelID:        model.ModelID,
			BaseURL:        model.Endpoint,
			APIKey:         model.APIKey,
			ContextWindow:  model.ContextWindow,
			SupportsVision: model.SupportsVision,
		},
		SystemPrompt:     compileSystemPrompt(agent.SystemPrompt, skills),
		PermissionMode:   permissionModeOf(agent.PermissionMode), // 二期 B5：智能体级配置，缺省 auto
		AgentContextMode: agent.ContextMode,
		Budgets:          Budgets{MaxRounds: 30},
		Thinking:         resolveThinking(requestThinking, agent.ThinkingMode),
		ToolSpecs:        toolSpecs,
		Skills:           skills,
	}, nil
}

// resolveModel 三级取值：请求 model → 智能体默认（ap_agent.model_no）→ 平台默认（is_default）。
// 每一级失败都报清楚是哪一级、为什么，文案原样透传给调用方。
func (s *GatewayService) resolveModel(ctx context.Context, agent *boundAgent, requestModel string) (*entity.Model, error) {
	if requestModel != "" {
		m, err := s.gateway.FindEnabledModelByName(ctx, requestModel)
		if err != nil {
			return nil, err
		}
		if m == nil {
			return nil, gwErr(400, "model_not_found",
				fmt.Sprintf("请求指定的模型 %q 未注册或已停用", requestModel))
		}
		return m, nil
	}
	if agent.ModelNo != "" {
		m, err := s.gateway.FindEnabledModelByNo(ctx, agent.ModelNo)
		if err != nil {
			return nil, err
		}
		if m == nil {
			return nil, gwErr(400, "model_not_found",
				fmt.Sprintf("智能体配置的默认模型 %s 不存在或已停用", agent.ModelNo))
		}
		return m, nil
	}
	m, err := s.gateway.FindDefaultModel(ctx)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, gwErr(400, "model_not_found",
			"请求和智能体都没有指定模型，且平台没有可用的默认模型")
	}
	return m, nil
}

// resolveThinking 思考链开关的三级取值：请求级 override 优先，其次智能体配置，缺省关闭。
//   - 请求级 "enabled"  → {true, true}：强制开启且展示（调试页用，看得见思考过程才好调）
//   - 请求级 "disabled" → {false, false}
//   - 请求级为空 → 看 agent.ThinkingMode：
//     enabled → {true, false}（开启不展示）
//     enabled_visible → {true, true}（开启并展示）
//     其他（含空串、disabled）→ {false, false}
func resolveThinking(requestThinking, agentMode string) ThinkingSpec {
	switch requestThinking {
	case "enabled":
		return ThinkingSpec{Enabled: true, Expose: true}
	case "disabled":
		return ThinkingSpec{Enabled: false, Expose: false}
	}
	switch agentMode {
	case "enabled":
		return ThinkingSpec{Enabled: true, Expose: false}
	case "enabled_visible":
		return ThinkingSpec{Enabled: true, Expose: true}
	}
	return ThinkingSpec{Enabled: false, Expose: false}
}

// buildToolSpecs 绑定的工具逐个转换，**输出顺序严格按 toolNos 的绑定顺序**——
// IN 查询的返回顺序由数据库决定，不能直接用，查回来后按绑定序重排。
// 被禁用/已删除的引用跳过（禁用不下发是规范），跳过的打一行 warn 方便排查
// 「页面绑了、模型却看不见」。模型不支持工具调用时不下发任何工具。
// ⚠ ap_tool 没有 side_effect 列（决策 D1 还没落到表上），列补上前一律按 false 下发。
func (s *GatewayService) buildToolSpecs(ctx context.Context, agentNo string, toolNos []string, model *entity.Model) ([]ToolSpec, error) {
	if !model.SupportsTools {
		return nil, nil
	}
	rows, err := s.gateway.FindEnabledToolsByNos(ctx, toolNos)
	if err != nil {
		return nil, err
	}
	byNo := make(map[string]entity.Tool, len(rows))
	for _, t := range rows {
		byNo[t.ToolNo] = t
	}
	specs := make([]ToolSpec, 0, len(toolNos))
	dropped := make([]string, 0)
	for _, no := range toolNos {
		t, ok := byNo[no]
		if !ok {
			dropped = append(dropped, no)
			continue
		}
		spec, err := toToolSpec(t)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	if len(dropped) > 0 {
		log.Printf("gateway: 智能体 %s 绑定的工具被禁用或已删除，未进快照: %v", agentNo, dropped)
	}
	return specs, nil
}

// toToolSpec 一条 ap_tool 行变成快照里的一条 toolSpec，顺带做可调性校验：
// 名字、endpoint、inputSchema 任何一样坏了，模型都无法对这个工具发起调用，而症状
// 出现在 worker 侧（模型静默不调 / 调用直接失败），离这里很远——所以在编译期就
// 带着工具名报 400，不下发坏配置。
func toToolSpec(t entity.Tool) (ToolSpec, error) {
	if strings.TrimSpace(t.Name) == "" {
		return ToolSpec{}, gwErr(400, "invalid_tool",
			fmt.Sprintf("工具 %s 的名称为空，模型无法引用它发起调用", t.ToolNo))
	}
	if strings.TrimSpace(t.Endpoint) == "" {
		return ToolSpec{}, gwErr(400, "invalid_tool",
			fmt.Sprintf("工具 %s 的 endpoint 为空，工具调用无处转发", t.Name))
	}
	schema, err := toolInputSchema(t)
	if err != nil {
		return ToolSpec{}, err
	}
	return ToolSpec{
		Name:        t.Name,
		Description: t.Description,
		Type:        "http",
		Endpoint:    t.Endpoint,
		InputSchema: schema,
		SideEffect:  t.SideEffect,
	}, nil
}

// toolInputSchema 把 ap_tool.param_schema 变成快照的 inputSchema（契约要求必填且顶层
// 是对象——function calling 的入参声明只认对象，别的形状模型直接没法调这个工具）。
// 工具注册允许留空表示无参工具（见 service/tool.go 的 validateParamSchema），留空时下发
// 无约束的对象 schema——直接塞空串，RawMessage 会让整个请求体在序列化时报错，
// 错误远离现场（api 层一句「请求体序列化失败」）。非法 JSON / 非对象同理，在这里带
// 工具名报 400，不静默丢。
func toolInputSchema(t entity.Tool) (json.RawMessage, error) {
	return inputSchemaFor(fmt.Sprintf("工具 %s", t.Name), t.ParamSchema)
}

// inputSchemaFor 通用的入参 schema 校验/兜底：留空下发无约束对象 schema，非法 JSON /
// 顶层非对象带 owner 报 400。owner 是错误文案里的主语（"工具 xxx" / "MCP xxx 的工具 yyy"）。
func inputSchemaFor(owner, rawSchema string) (json.RawMessage, error) {
	schema := strings.TrimSpace(rawSchema)
	if schema == "" {
		return json.RawMessage(`{"type":"object"}`), nil
	}
	if !json.Valid([]byte(schema)) {
		return nil, gwErr(400, "invalid_tool_schema",
			fmt.Sprintf("%s 的入参 schema 不是合法 JSON，模型无法调用该工具", owner))
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(schema), &obj); err != nil {
		return nil, gwErr(400, "invalid_tool_schema",
			fmt.Sprintf("%s 的入参 schema 顶层不是 JSON 对象，模型无法调用该工具", owner))
	}
	return json.RawMessage(schema), nil
}

// buildMcpToolSpecs 绑定且启用的 MCP Server 的工具清单（tools/list 探测缓存）逐条展开
// 为 toolSpec（type=mcp、endpoint=server 地址），**排在全部 HTTP 工具之后**，
// server 按绑定顺序、server 内按缓存数组顺序——快照顺序必须确定。
//
// 对模型而言 MCP 工具与 HTTP 工具完全同构（都是 function calling 声明）；执行通道在
// worker 侧（下期，工具链负责人），本期 worker 对 type!=http 返回"通道尚未接通"占位，不打挂链路。
//
// 撞名返回 400 而不是静默去重：模型按名字发起调用，重名意味着"调到哪个看运气"，
// 这比报错糟糕得多。tools 缓存为空的 server（还没探测过）跳过并打 warn。
// 第二个返回值是 工具名 → 所属 MCP Server 名，预览接口靠它标注每条工具来自哪个 server；
// 真实编译（BuildSnapshot）不需要，忽略即可。
func (s *GatewayService) buildMcpToolSpecs(ctx context.Context, agentNo string, mcpNos []string, model *entity.Model, existing []ToolSpec) ([]ToolSpec, map[string]string, error) {
	if !model.SupportsTools || len(mcpNos) == 0 {
		return nil, nil, nil
	}
	rows, err := s.gateway.FindEnabledMcpsByNos(ctx, mcpNos)
	if err != nil {
		return nil, nil, err
	}
	byNo := make(map[string]entity.Mcp, len(rows))
	for _, m := range rows {
		byNo[m.McpNo] = m
	}
	taken := make(map[string]string, len(existing)) // 工具名 → 来源，撞名时报清楚和谁撞了
	for _, spec := range existing {
		taken[spec.Name] = fmt.Sprintf("工具 %s", spec.Name)
	}
	specs := make([]ToolSpec, 0)
	owner := make(map[string]string) // 工具名 → 所属 MCP Server 名
	dropped := make([]string, 0)
	emptyCache := make([]string, 0)
	for _, no := range mcpNos {
		m, ok := byNo[no]
		if !ok {
			dropped = append(dropped, no)
			continue
		}
		tools, err := entity.UnmarshalMcpTools(m.Tools)
		if err != nil {
			return nil, nil, gwErr(400, "invalid_mcp_tools",
				fmt.Sprintf("MCP %s 的工具缓存不是合法 JSON，需重新探测后再绑定", m.Name))
		}
		if len(tools) == 0 {
			emptyCache = append(emptyCache, no)
			continue
		}
		for _, t := range tools {
			if strings.TrimSpace(t.Name) == "" {
				return nil, nil, gwErr(400, "invalid_tool",
					fmt.Sprintf("MCP %s 的工具缓存里有名称为空的条目，模型无法引用它发起调用", m.Name))
			}
			if src, clash := taken[t.Name]; clash {
				return nil, nil, gwErr(400, "invalid_tool",
					fmt.Sprintf("MCP %s 的工具 %s 与%s重名，模型按名字发起调用会指向不明", m.Name, t.Name, src))
			}
			schema, err := inputSchemaFor(fmt.Sprintf("MCP %s 的工具 %s", m.Name, t.Name), t.InputSchema)
			if err != nil {
				return nil, nil, err
			}
			taken[t.Name] = fmt.Sprintf("MCP %s 的同名工具", m.Name)
			owner[t.Name] = m.Name
			specs = append(specs, ToolSpec{
				Name:        t.Name,
				Description: t.Description,
				Type:        "mcp",
				Endpoint:    m.Endpoint,
				InputSchema: schema,
				// MCP 工具没声明 readOnlyHint=true 的一律按有副作用处理：不重试、ask 模式要确认
				SideEffect: t.ReadOnly == nil || !*t.ReadOnly,
			})
		}
	}
	if len(dropped) > 0 {
		log.Printf("gateway: 智能体 %s 绑定的 MCP 被禁用或已删除，未进快照: %v", agentNo, dropped)
	}
	if len(emptyCache) > 0 {
		log.Printf("gateway: 智能体 %s 绑定的 MCP 工具缓存为空（还没探测过），未进快照: %v", agentNo, emptyCache)
	}
	return specs, owner, nil
}

// buildSkills 绑定技能连正文一起放进快照，**输出顺序严格按 refs 的绑定顺序**——
// 技能清单段在 systemPrompt 里的行序随之等于绑定顺序，不再受 ap_skill 的写入序影响。
// 引用的 Version 非空就锁定那个版本（agent CRUD 切到 ap_* 后新绑定都带真实版本，
// 见 entity.AgentCapability 的注释）；空串表示没锁（迁移前的历史绑定行），取同编号
// 启用的最新一行（mapper 按 id 升序返回，后写的覆盖先写的）。
// 锁的版本被禁用/删除、或整个编号都查不到的引用跳过（禁用不下发是规范），
// 跳过的打一行 warn 方便排查「页面绑了、快照里没有」。
func (s *GatewayService) buildSkills(ctx context.Context, agentNo string, refs []entity.AgentSkill) ([]SkillContent, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	nos := make([]string, 0, len(refs))
	for _, r := range refs {
		nos = append(nos, r.SkillNo)
	}
	rows, err := s.gateway.FindEnabledSkillsByNos(ctx, nos)
	if err != nil {
		return nil, err
	}
	latest := make(map[string]entity.Skill, len(rows))
	exact := make(map[string]entity.Skill, len(rows))
	for _, row := range rows {
		latest[row.SkillNo] = row // id 升序遍历，后写的覆盖先写的 = 每个编号留最新一行
		exact[row.SkillNo+"@"+row.Version] = row
	}
	skills := make([]SkillContent, 0, len(refs))
	dropped := make([]string, 0)
	seen := make(map[string]bool, len(refs))
	for _, r := range refs {
		if seen[r.SkillNo] {
			continue
		}
		row, ok := pickSkillRow(r, latest, exact)
		if !ok {
			dropped = append(dropped, skillRefLabel(r))
			continue
		}
		seen[r.SkillNo] = true
		skills = append(skills, toSkillContent(row))
	}
	if len(dropped) > 0 {
		log.Printf("gateway: 智能体 %s 绑定的技能被禁用或已删除，未进快照: %v", agentNo, dropped)
	}
	return skills, nil
}

// pickSkillRow 一条绑定引用挑出它该用的技能行：锁了版本取那个版本（不在启用行里
// 就当没绑——技能升版后旧绑定失效，需重新绑定），没锁取最新启用版。
func pickSkillRow(r entity.AgentSkill, latest, exact map[string]entity.Skill) (entity.Skill, bool) {
	if r.Version != "" {
		row, ok := exact[r.SkillNo+"@"+r.Version]
		return row, ok
	}
	row, ok := latest[r.SkillNo]
	return row, ok
}

// skillRefLabel 日志里标识一条技能引用：锁了版本带上版本号，方便对着 ap_skill 查。
func skillRefLabel(r entity.AgentSkill) string {
	if r.Version == "" {
		return r.SkillNo
	}
	return r.SkillNo + "@" + r.Version
}

// toSkillContent 一行 ap_skill 变成快照里的一条技能。object_key 非空走提货单、
// 不下发正文；为空回退下发正文全文，口径见 SkillContent 的结构体注释。
func toSkillContent(row entity.Skill) SkillContent {
	sc := SkillContent{
		Name:        row.Name,
		Description: row.Description,
		Version:     row.Version,
		HasScript:   row.HasScripts,
		Enforcement: row.Enforcement,
	}
	if row.ObjectKey != "" {
		sc.ObjectKey = row.ObjectKey
		sc.Sha256 = row.ContentSHA256
		sc.SizeBytes = row.SizeBytes
	} else {
		sc.Content = row.Content
	}
	return sc
}

// compileSystemPrompt 智能体提示词 + 技能清单段，格式按 PROTOCOL.md 第 4 节：
// 一行一个技能 `名称 — 描述`，描述直接用技能表里的，不改写。
func compileSystemPrompt(base string, skills []SkillContent) string {
	if base == "" {
		base = "你是一个助手。"
	}
	frag := skillListFragment(skills)
	if frag == "" {
		return base
	}
	return base + "\n\n" + frag
}

// skillListFragment 技能清单段正文（不含与提示词之间的空行）。单独拆出来是因为预览
// 接口要原样展示这一段——预览和真实编译必须出自同一处，不能两边各拼一份。
func skillListFragment(skills []SkillContent) string {
	if len(skills) == 0 {
		return ""
	}
	var required, optional []SkillContent
	for _, s := range skills {
		if s.Enforcement == "required" {
			required = append(required, s)
		} else {
			optional = append(optional, s)
		}
	}
	var b strings.Builder
	if len(required) > 0 {
		b.WriteString("# 必须遵守的规程\n以下规程与当前任务匹配时，你必须先调用 read_skill 工具（参数 name 填规程名）取得完整规程，严格按规程执行；未取得规程前不得作答，也不得凭记忆概述规程内容。\n")
		for _, s := range required {
			fmt.Fprintf(&b, "- %s — %s\n", s.Name, s.Description)
		}
	}
	if len(optional) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("# 可用技能\n以下技能与当前任务匹配时，先调用 read_skill 工具（参数 name 填技能名）获取完整规程，再按规程执行。\n")
		for _, s := range optional {
			fmt.Fprintf(&b, "- %s — %s\n", s.Name, s.Description)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// BuildPreview 编译预览：与 BuildSnapshot 同一套查询与展开逻辑，差别只有三处——
// 不校验运行状态（停用的也要能预览）、模型取值失败降级为「未配置」而不报错、
// 不输出模型连接信息（密钥永不出后端）。前端调试台/详情页靠它回答
// 「这次调用实际会带上什么」，字段对齐前端 GatewayPreview（src/service/agent.ts）。
func (s *GatewayService) BuildPreview(ctx context.Context, agentNo string) (*resp.AgentPreviewResp, error) {
	agent, err := s.loadAgent(ctx, agentNo)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, gwErr(404, "agent_not_found", fmt.Sprintf("智能体不存在: %s", agentNo))
	}

	model, from, err := s.previewModel(ctx, agent)
	if err != nil {
		return nil, err
	}

	skills, err := s.buildSkills(ctx, agent.AgentNo, agent.SkillRefs)
	if err != nil {
		return nil, err
	}

	out := &resp.AgentPreviewResp{
		Model:            resp.PreviewModel{From: from},
		SystemPrompt:     agent.SystemPrompt,
		SkillFragment:    skillListFragment(skills),
		SubAgentFragment: "", // Multi-Agent 一期不做
		Tools:            []resp.PreviewTool{},
	}
	if model != nil {
		out.Model.Name = model.Name
		out.Model.SupportsTools = model.SupportsTools
	}

	// 工具声明与真实编译同源。模型明确不支持工具调用 → 如实给空（真实调用也不会下发）；
	// 模型还没配置 → 仍展开清单（预览的意义是看配置本身，真实调用此时会 400 model_not_found）。
	if model == nil || model.SupportsTools {
		expand := model
		if expand == nil {
			expand = &entity.Model{SupportsTools: true}
		}
		specs, err := s.buildToolSpecs(ctx, agent.AgentNo, agent.ToolNos, expand)
		if err != nil {
			return nil, err
		}
		mcpSpecs, mcpOwner, err := s.buildMcpToolSpecs(ctx, agent.AgentNo, agent.McpNos, expand, specs)
		if err != nil {
			return nil, err
		}
		for _, sp := range specs {
			out.Tools = append(out.Tools, resp.PreviewTool{Name: sp.Name, Source: "tool"})
		}
		for _, sp := range mcpSpecs {
			out.Tools = append(out.Tools, resp.PreviewTool{Name: sp.Name, Source: "mcp", Note: "来自 MCP " + mcpOwner[sp.Name]})
		}
	}
	if len(skills) > 0 {
		out.Tools = append(out.Tools, resp.PreviewTool{Name: "read_skill", Source: "gateway",
			Note: "运行时自动注入：模型据此从快照本地取技能正文"})
	}
	return out, nil
}

// previewModel 预览用的模型取值：与 resolveModel 同样的层级（智能体默认 → 平台默认，
// 预览没有「请求指定」一级），但查不到不报错——返回 (nil, "未配置")，预览页面要能
// 展示"配置有问题"这个事实本身。
func (s *GatewayService) previewModel(ctx context.Context, agent *boundAgent) (*entity.Model, string, error) {
	if agent.ModelNo != "" {
		m, err := s.gateway.FindEnabledModelByNo(ctx, agent.ModelNo)
		if err != nil {
			return nil, "", err
		}
		if m != nil {
			return m, "智能体默认", nil
		}
	}
	m, err := s.gateway.FindDefaultModel(ctx)
	if err != nil {
		return nil, "", err
	}
	if m != nil {
		return m, "平台默认", nil
	}
	return nil, "未配置", nil
}

// ⚠ McpEnabledList 曾经在这里（MCP 还没有正式域时，GET /mcp/enabled 只能挂在网关的
// 只读面上）。MCP 正式域落地后它搬到了 McpService，走 McpMapper 而不是 GatewayMapper。
// 网关这边的编译逻辑不受影响：buildMcpToolSpecs 仍然用 GatewayMapper.FindEnabledMcpsByNos。

// ApprovedCall 用户确认过的一次工具调用，原样来自 approval_required 帧。
type ApprovedCall struct {
	ApprovalKey string         `json:"approvalKey"`
	Tool        string         `json:"tool"`
	Args        map[string]any `json:"args"`
}

// permissionModeOf 智能体权限模式下发值：只认 auto / ask / readonly，其余（含空串）按 auto。
// 显式下发，不能留空——worker 收到空值默认 ask，会拦住所有有副作用的工具。
func permissionModeOf(mode string) string {
	switch mode {
	case "ask", "readonly":
		return mode
	}
	return "auto"
}

// AgentNoByToken 按调用凭证查智能体编号（文件上传等 /v1 接口鉴权用）。凭证无效返回 401 错误。
func (s *GatewayService) AgentNoByToken(ctx context.Context, token string) (string, error) {
	agent, err := s.gateway.FindAgentByToken(ctx, token)
	if err != nil {
		return "", err
	}
	if agent == nil {
		return "", ErrUnauthorized("调用凭证无效")
	}
	return agent.AgentNo, nil
}

// VisionModel 平台的视觉模型（解析图片用）；没有能看图的模型时返回 nil。
func (s *GatewayService) VisionModel(ctx context.Context) (*SnapshotModel, error) {
	m, err := s.gateway.FindVisionModel(ctx)
	if err != nil || m == nil {
		return nil, err
	}
	return &SnapshotModel{ModelID: m.ModelID, BaseURL: m.Endpoint, APIKey: m.APIKey,
		ContextWindow: m.ContextWindow, SupportsVision: true}, nil
}
