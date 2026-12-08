package service

import (
	"context"
	"time"

	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/convert"
	"backend/internal/model/dto"
	"backend/internal/util/bean"
	"backend/internal/util/generateNoUtil"
	"backend/internal/util/token"
)

// AgentService 智能体的领域逻辑：增删改、启停、复制。
//
// 不认识 HTTP，也不认识 Req/Resp——出入参一律是 dto，这样落库消费者、定时任务、
// 以后拆出去的 gRPC 服务都能调同一个方法，不用先造一个假的请求体。
//
// # 存储结构
//
// 主表 ap_agent（entity.Agent）只存标量字段；绑定的工具/MCP/技能全部拆到关联表
// ap_agent_capability（entity.AgentCapability，ref_type+ref_no[+version]），不再是
// 主表上的 JSON 列——这是本文件相对旧版（entity.Agent → 表 agent，JSON 列存绑定）
// 最大的结构变化，写法照抄 SkillService 对 ap_skill_requirement 的处理（同一个
// "主表 + 关联表同事务写，先删后插整体替换"模式）。
//
// # Multi-Agent 暂不落库
//
// multiAgent / subAgentNos 这两个字段本次改造**不落库**：接口层面仍然收发它们
// （前端 AgentInput/Agent 还带着，见 agent-platform-frontend/src/service/agent.ts），
// 但 Create/Update 忽略提交的值，读取时恒为 false / []——相当于先在后端侧把这个功能
// 关掉。ap_agent_capability 现有的 ref_type（model/tool/mcp/skill）没有"子智能体"
// 这一类，等设计好子智能体怎么进关系表（新 ref_type，还是单独一列）再一并做。
//
// # 出参里的绑定信息是解析好的，不是裸编号
//
// AgentOut.Tools/Skills 是查完 ap_tool/ap_skill 拼出来的完整信息，不是 ap_agent_capability
// 存的裸 tool_no/skill_no——前端详情页以前要展示这些就得自己拉全量工具/技能目录做
// id→对象匹配（`/tool?pageSize=200` 那种写法），现在直接在响应里给全，那两个请求前端
// 可以不用再发了。这也是为什么 AgentService 依赖 tools/skills/skillReqs 三个别的域的
// mapper——跟 ModelService 依赖 AgentCapabilityMapper/AgentMapper 做删除前引用检查是
// 同一个"service 之间不直接互相依赖，都通过 mapper"的约定，不引入 SkillService。
// McpNos 还是裸编号：ap_mcp 表没建，没有地方可查。
type AgentService struct {
	agents    *mapper.AgentMapper
	caps      *mapper.AgentCapabilityMapper
	tools     *mapper.ToolMapper
	skills    *mapper.SkillMapper
	skillReqs *mapper.SkillRequirementMapper
	txm       *mapper.TransactionManager
}

func NewAgentService(
	agents *mapper.AgentMapper,
	caps *mapper.AgentCapabilityMapper,
	tools *mapper.ToolMapper,
	skills *mapper.SkillMapper,
	skillReqs *mapper.SkillRequirementMapper,
	txm *mapper.TransactionManager,
) *AgentService {
	return &AgentService{agents: agents, caps: caps, tools: tools, skills: skills, skillReqs: skillReqs, txm: txm}
}

// AgentPage 分页。过滤与翻页全在 SQL 里，这里只负责把行装成视图（含能力绑定）。
func (s *AgentService) AgentPage(ctx context.Context, in dto.AgentPageIn) (*dto.AgentPageOut, error) {
	rows, total, err := s.agents.FindPage(ctx, convert.ToAgentPageCondition(in))
	if err != nil {
		return nil, err
	}
	items, err := s.toAgentOutList(ctx, rows)
	if err != nil {
		return nil, err
	}
	return &dto.AgentPageOut{Items: items, Total: total}, nil
}

// AgentDetail 详情。
func (s *AgentService) AgentDetail(ctx context.Context, in dto.AgentDetailIn) (*dto.AgentOut, error) {
	row, err := s.mustFind(ctx, in.AgentNo)
	if err != nil {
		return nil, err
	}
	out, err := s.toAgentOut(ctx, *row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// AgentCreate 新建。默认 running——智能体一建好就该能被网关调用，不需要额外的
// "发布"步骤（前端也没有这个概念）。
func (s *AgentService) AgentCreate(ctx context.Context, in dto.AgentCreateIn) (*dto.AgentOut, error) {
	tok, err := token.New()
	if err != nil {
		return nil, err
	}
	row := entity.Agent{
		AgentNo:        generateNoUtil.New(enum.NoPrefixAgent),
		Name:           in.Name,
		Description:    in.Description,
		Token:          tok,
		SystemPrompt:   in.SystemPrompt,
		ModelNo:        in.ModelNo,
		Status:         enum.AgentRunning.String(),
		ThinkingMode:   normalizeThinkingMode(in.ThinkingMode),
		PermissionMode: normalizePermissionMode(in.PermissionMode),
		ContextMode:    normalizeContextMode(in.ContextMode),
		CreatedBy:      in.CreatedBy,
	}
	err = s.txm.Do(ctx, func(ctx context.Context) error {
		if err := s.agents.Create(ctx, &row); err != nil {
			return err
		}
		return s.caps.ReplaceByAgentNo(ctx, row.AgentNo, toCapabilityRows(row.AgentNo, in.ToolNos, in.McpNos, in.Skills))
	})
	if err != nil {
		return nil, err
	}
	out, err := s.toAgentOut(ctx, row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// AgentUpdate 编辑配置。**原地生效，不产生新版本**——改完立刻就是网关看到的样子。
func (s *AgentService) AgentUpdate(ctx context.Context, in dto.AgentUpdateIn) (*dto.AgentOut, error) {
	row, err := s.mustFind(ctx, in.AgentNo)
	if err != nil {
		return nil, err
	}
	err = s.txm.Do(ctx, func(ctx context.Context) error {
		if err := s.agents.UpdateByNo(ctx, in.AgentNo, map[string]any{
			"name":            in.Name,
			"description":     in.Description,
			"system_prompt":   in.SystemPrompt,
			"model_no":        in.ModelNo,
			"thinking_mode":   normalizeThinkingMode(in.ThinkingMode),
			"permission_mode": normalizePermissionMode(in.PermissionMode),
			"context_mode":    normalizeContextMode(in.ContextMode),
		}); err != nil {
			return err
		}
		return s.caps.ReplaceByAgentNo(ctx, in.AgentNo, toCapabilityRows(in.AgentNo, in.ToolNos, in.McpNos, in.Skills))
	})
	if err != nil {
		return nil, err
	}

	// 更新后的字段就地写回已经查出来的那一行，省一次"改完再查一遍"的往返。
	row.Name, row.Description, row.SystemPrompt, row.ModelNo = in.Name, in.Description, in.SystemPrompt, in.ModelNo
	row.ThinkingMode = normalizeThinkingMode(in.ThinkingMode)
	row.PermissionMode = normalizePermissionMode(in.PermissionMode)
	row.ContextMode = normalizeContextMode(in.ContextMode)

	out, err := s.toAgentOut(ctx, *row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// AgentDelete 删除。
//
// ⚠ 不再检查"是否被别的智能体设为子智能体"——旧版这里有个 FindSubAgentReferrers 检查，
// 但子智能体绑定本次改造没有落库（见模块级注释），自然也没有能查的地方了，等
// Multi-Agent 重新设计存储时一并把这个删除前置检查加回来。
func (s *AgentService) AgentDelete(ctx context.Context, in dto.AgentDeleteIn) error {
	if _, err := s.mustFind(ctx, in.AgentNo); err != nil {
		return err
	}
	return s.txm.Do(ctx, func(ctx context.Context) error {
		if err := s.caps.DeleteByAgentNo(ctx, in.AgentNo); err != nil {
			return err
		}
		return s.agents.DeleteByNo(ctx, in.AgentNo)
	})
}

// AgentStatusUpdate 启动 / 停止。
func (s *AgentService) AgentStatusUpdate(ctx context.Context, in dto.AgentStatusUpdateIn) (*dto.AgentOut, error) {
	row, err := s.mustFind(ctx, in.AgentNo)
	if err != nil {
		return nil, err
	}
	if row.Status != in.Status {
		if err := s.agents.UpdateByNo(ctx, in.AgentNo, map[string]any{"status": in.Status}); err != nil {
			return nil, err
		}
		row.Status = in.Status
	}
	out, err := s.toAgentOut(ctx, *row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// AgentCopy 复制一份配置：新编号、新凭证、名称加「副本」后缀，**强制停用**——
// 一个凭证在没人看过它之前不该悄悄开始接受调用，即使原件是 running 状态。
// 能力绑定（工具/MCP/技能）原样复制一份，指向新的 agent_no。
func (s *AgentService) AgentCopy(ctx context.Context, in dto.AgentCopyIn) (*dto.AgentOut, error) {
	src, err := s.mustFind(ctx, in.AgentNo)
	if err != nil {
		return nil, err
	}
	tok, err := token.New()
	if err != nil {
		return nil, err
	}
	row := bean.New[entity.Agent](*src, func(a *entity.Agent) {
		a.ID = 0 // 清掉源行的自增主键，避免 gorm 把它当"更新已有行"处理
		a.AgentNo = generateNoUtil.New(enum.NoPrefixAgent)
		a.Name = src.Name + " 副本"
		a.Token = tok
		a.Status = enum.AgentStopped.String()
		// CreatedAt/UpdatedAt 同理清零：bean 把源行的值原样拷过来了，不清掉的话
		// gorm 认为"调用方已经显式赋过值"，Create 时就不会再自动填成当前时间。
		a.CreatedAt = time.Time{}
		a.UpdatedAt = time.Time{}
	})

	err = s.txm.Do(ctx, func(ctx context.Context) error {
		if err := s.agents.Create(ctx, &row); err != nil {
			return err
		}
		srcCaps, err := s.caps.FindByAgentNo(ctx, src.AgentNo)
		if err != nil {
			return err
		}
		newCaps := make([]entity.AgentCapability, len(srcCaps))
		for i, c := range srcCaps {
			newCaps[i] = entity.AgentCapability{AgentNo: row.AgentNo, RefType: c.RefType, RefNo: c.RefNo, Version: c.Version}
		}
		return s.caps.ReplaceByAgentNo(ctx, row.AgentNo, newCaps)
	})
	if err != nil {
		return nil, err
	}

	out, err := s.toAgentOut(ctx, row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// normalizeContextMode 空串归一成 shadow（与列缺省一致）。
func normalizeContextMode(mode string) string {
	if mode == "" {
		return "shadow"
	}
	return mode
}

// normalizePermissionMode 空串归一成 auto（与列缺省一致）。
func normalizePermissionMode(mode string) string {
	if mode == "" {
		return "auto"
	}
	return mode
}

// normalizeThinkingMode 空串归一成 disabled——req 层 omitempty 允许不传，落库时补上
// 缺省值，别让 thinking_mode 列出现空串（gateway.resolveThinking 虽把空串当关闭处理，
// 但列上的合法值就三个，见 sql/20260828/01-ap_agent加thinking_mode.sql）。
// 枚举合法性由 req 层 binding oneof 挡住，这里不重复校验。
func normalizeThinkingMode(mode string) string {
	if mode == "" {
		return "disabled"
	}
	return mode
}

// mustFind 查不到就返回 404 业务错误。**状态码由领域层声明**，api / biz 都不做翻译。
func (s *AgentService) mustFind(ctx context.Context, agentNo string) (*entity.Agent, error) {
	row, err := s.agents.FindByNo(ctx, agentNo)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound("智能体不存在")
	}
	return row, nil
}

// toCapabilityRows 把三组绑定字段展开成要写进 ap_agent_capability 的行，
// Create 和 Update 都要做这一步，抽出来避免两处各写一遍。
func toCapabilityRows(agentNo string, toolNos, mcpNos []string, skills []entity.AgentSkill) []entity.AgentCapability {
	rows := make([]entity.AgentCapability, 0, len(toolNos)+len(mcpNos)+len(skills))
	for _, no := range toolNos {
		rows = append(rows, entity.AgentCapability{AgentNo: agentNo, RefType: enum.RefTypeTool.String(), RefNo: no})
	}
	for _, no := range mcpNos {
		rows = append(rows, entity.AgentCapability{AgentNo: agentNo, RefType: enum.RefTypeMcp.String(), RefNo: no})
	}
	for _, sk := range skills {
		rows = append(rows, entity.AgentCapability{
			AgentNo: agentNo, RefType: enum.RefTypeSkill.String(), RefNo: sk.SkillNo, Version: sk.Version,
		})
	}
	return rows
}

// splitCapabilities toCapabilityRows 的逆操作：查出来的绑定行按 ref_type 分拣回
// 三组字段。三个返回值一律初始化成非 nil 空切片——JSON 数组列不该序列化成 null。
func splitCapabilities(rows []entity.AgentCapability) (toolNos, mcpNos []string, skills []entity.AgentSkill) {
	toolNos, mcpNos, skills = []string{}, []string{}, []entity.AgentSkill{}
	for _, r := range rows {
		switch r.RefType {
		case enum.RefTypeTool.String():
			toolNos = append(toolNos, r.RefNo)
		case enum.RefTypeMcp.String():
			mcpNos = append(mcpNos, r.RefNo)
		case enum.RefTypeSkill.String():
			skills = append(skills, entity.AgentSkill{SkillNo: r.RefNo, Version: r.Version})
			// ref_type=model 的绑定不会出现：默认模型走 ap_agent.model_no，不经关系表。
		}
	}
	return
}

// toAgentOut entity → 领域视图，**就地用 bean**（不进 model/convert：那个包是
// req/resp/dto 边界的转换，entity → dto 这一步在 service 内部完成）。同名字段一行
// 拷完，能力绑定单独查出来解析，MultiAgent/SubAgentNos 恒为 false/[]（见模块级注释）。
func (s *AgentService) toAgentOut(ctx context.Context, row entity.Agent) (dto.AgentOut, error) {
	caps, err := s.caps.FindByAgentNo(ctx, row.AgentNo)
	if err != nil {
		return dto.AgentOut{}, err
	}
	toolNos, mcpNos, skillRefs := splitCapabilities(caps)
	tools, err := s.resolveTools(ctx, toolNos)
	if err != nil {
		return dto.AgentOut{}, err
	}
	skills, err := s.resolveSkills(ctx, skillRefs)
	if err != nil {
		return dto.AgentOut{}, err
	}
	out := bean.New[dto.AgentOut](row)
	out.Tools, out.McpNos, out.Skills = tools, mcpNos, skills
	out.MultiAgent = false
	out.SubAgentNos = []string{}
	return out, nil
}

// toAgentOutList 批量转换，能力绑定一次查完按 AgentNo 分组——避免列表接口逐行查
// ap_agent_capability（N+1），理由同 AgentCapabilityMapper.FindByAgentNos 的注释。
// 工具/技能的展示信息仍是逐条解析（resolveTools/resolveSkills），量级同 SkillService
// 解析 requires 展示名的做法——都是"平台上注册了多少个工具/技能"这个规模，不做批量。
func (s *AgentService) toAgentOutList(ctx context.Context, rows []entity.Agent) ([]dto.AgentOut, error) {
	if len(rows) == 0 {
		return []dto.AgentOut{}, nil
	}
	agentNos := make([]string, len(rows))
	for i, row := range rows {
		agentNos[i] = row.AgentNo
	}
	caps, err := s.caps.FindByAgentNos(ctx, agentNos)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]entity.AgentCapability, len(rows))
	for _, c := range caps {
		grouped[c.AgentNo] = append(grouped[c.AgentNo], c)
	}

	out := make([]dto.AgentOut, len(rows))
	for i, row := range rows {
		toolNos, mcpNos, skillRefs := splitCapabilities(grouped[row.AgentNo])
		tools, err := s.resolveTools(ctx, toolNos)
		if err != nil {
			return nil, err
		}
		skills, err := s.resolveSkills(ctx, skillRefs)
		if err != nil {
			return nil, err
		}
		o := bean.New[dto.AgentOut](row)
		o.Tools, o.McpNos, o.Skills = tools, mcpNos, skills
		o.MultiAgent = false
		o.SubAgentNos = []string{}
		out[i] = o
	}
	return out, nil
}

// resolveTools 把绑定的工具编号解析成完整信息，供前端直接展示。被删掉的（查不到）
// 直接跳过——和网关侧 buildToolSpecs"缺失就不下发"是同一个产品决定。
func (s *AgentService) resolveTools(ctx context.Context, toolNos []string) ([]dto.AgentToolOut, error) {
	out := make([]dto.AgentToolOut, 0, len(toolNos))
	for _, no := range toolNos {
		t, err := s.tools.FindByNo(ctx, no)
		if err != nil {
			return nil, err
		}
		if t == nil {
			continue
		}
		out = append(out, dto.AgentToolOut{
			ToolNo: t.ToolNo, Name: t.Name, Description: t.Description,
			Endpoint: t.Endpoint, Sandbox: t.Sandbox, Status: t.Status,
		})
	}
	return out, nil
}

// resolveSkills 把绑定的技能（skillNo + 锁定版本）解析成完整信息展示——Name/
// Description/Status/Requires 取的是该编号**最新版本**的（和以前前端拿全量技能目录
// 展示的口径一致，见 dto.AgentSkillOut 的注释），Version 是绑定时锁的、LatestVersion
// 是当前最新的，两者给前端自己比对着提示"目录已有新版本"。技能被整个删掉的跳过。
func (s *AgentService) resolveSkills(ctx context.Context, refs []entity.AgentSkill) ([]dto.AgentSkillOut, error) {
	out := make([]dto.AgentSkillOut, 0, len(refs))
	for _, ref := range refs {
		latest, err := s.skills.FindLatestByNo(ctx, ref.SkillNo)
		if err != nil {
			return nil, err
		}
		if latest == nil {
			continue
		}
		reqRows, err := s.skillReqs.FindBySkillVersion(ctx, latest.SkillNo, latest.Version)
		if err != nil {
			return nil, err
		}
		requires, err := s.resolveSkillRequirements(ctx, reqRows)
		if err != nil {
			return nil, err
		}
		out = append(out, dto.AgentSkillOut{
			SkillNo: ref.SkillNo, Version: ref.Version,
			Name: latest.Name, Description: latest.Description, Status: latest.Status,
			LatestVersion: latest.Version, Requires: requires,
		})
	}
	return out, nil
}

// resolveSkillRequirements 把技能自己的依赖清单解析成展示名，写法照抄
// SkillService.toRequirementOutList——两边不共用是因为 service 之间不直接依赖别的
// service，只依赖 mapper（见模块级注释），量不大，重复这十几行比引入耦合划算。
func (s *AgentService) resolveSkillRequirements(ctx context.Context, rows []entity.SkillRequirement) ([]dto.SkillRequirementOut, error) {
	out := make([]dto.SkillRequirementOut, len(rows))
	for i, row := range rows {
		refName := ""
		if row.RefType == enum.RefTypeTool.String() {
			tool, err := s.tools.FindByNo(ctx, row.RefNo)
			if err != nil {
				return nil, err
			}
			if tool != nil {
				refName = tool.Name
			}
		}
		out[i] = dto.SkillRequirementOut{RefType: row.RefType, RefNo: row.RefNo, RefName: refName}
	}
	return out, nil
}
