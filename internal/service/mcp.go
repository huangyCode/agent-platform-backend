package service

import (
	"context"
	"encoding/json"
	"log"
	"time"

	mcpclient "backend/internal/client/mcp"
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/convert"
	"backend/internal/model/dto"
	"backend/internal/util/bean"
	"backend/internal/util/generateNoUtil"
)

// McpService MCP Server 的领域逻辑：增删改、启停、工具清单探测。
//
// MCP 是注册表 + 一份探测缓存，不是运行时对象——**这里没有"调用 MCP 工具"这回事**，
// 那是 worker 的事（agent-platform-work）。本服务只回答"平台上注册了哪些 Server、
// 哪些可用、它们各自暴露了什么工具"。
//
// 依赖里的 caps 只用来做删除前的引用检查，不做任何写入；probe 是探测用的最小
// MCP 客户端，管理面专用。
type McpService struct {
	mcps  *mapper.McpMapper
	caps  *mapper.AgentCapabilityMapper
	probe *mcpclient.Client
}

func NewMcpService(mcps *mapper.McpMapper, caps *mapper.AgentCapabilityMapper, probe *mcpclient.Client) *McpService {
	return &McpService{mcps: mcps, caps: caps, probe: probe}
}

// McpPage 分页。过滤与翻页全在 SQL 里，这里只负责把行装成视图。
func (s *McpService) McpPage(ctx context.Context, in dto.McpPageIn) (*dto.McpPageOut, error) {
	rows, total, err := s.mcps.FindPage(ctx, convert.ToMcpPageCondition(in))
	if err != nil {
		return nil, err
	}
	return &dto.McpPageOut{Items: toMcpOutList(rows), Total: total}, nil
}

// McpEnabledList 可用 MCP 清单，不分页。
//
// 智能体表单勾选 MCP、技能声明依赖、调试台展示绑定关系都用它：那些列表没有翻页，
// 用分页接口的话第 21 台 Server 就再也选不到了。**只列 enabled**——禁用的 MCP 即使
// 绑上去，网关下次编译时也不会展开（buildMcpToolSpecs 只查 status=enabled）。
//
// ⚠ 这个方法原来在 GatewayService 上（那时 MCP 只有网关一个读取面，路由挂在
// GatewayAPI），MCP 正式域落地时按 gateway_api.go 里写好的计划搬到了这里。
func (s *McpService) McpEnabledList(ctx context.Context) ([]dto.McpOut, error) {
	rows, err := s.mcps.FindByStatus(ctx, enum.RunnableEnabled.String())
	if err != nil {
		return nil, err
	}
	return toMcpOutList(rows), nil
}

// McpDetail 详情。
func (s *McpService) McpDetail(ctx context.Context, in dto.McpDetailIn) (*dto.McpOut, error) {
	row, err := s.mustFindMcp(ctx, in.McpNo)
	if err != nil {
		return nil, err
	}
	out := toMcpOut(*row)
	return &out, nil
}

// McpCreate 新建。默认 enabled——注册进来就是给人用的，不需要额外的"上架"步骤。
//
// **tools 留空、tools_synced_at 留 NULL**：工具清单只能靠探测写入，不是人填的。
// 新建完前端会引导去点「重新探测」，探测不到之前这台 Server 绑到智能体上也只是
// 展开出零个工具，不影响别的能力。
func (s *McpService) McpCreate(ctx context.Context, in dto.McpCreateIn) (*dto.McpOut, error) {
	if err := validateMcpParamSchema(in.ParamSchema); err != nil {
		return nil, err
	}
	if err := s.checkMcpNameFree(ctx, in.Name, ""); err != nil {
		return nil, err
	}
	row := entity.Mcp{
		McpNo:       generateNoUtil.New(enum.NoPrefixMcp),
		Name:        in.Name,
		Endpoint:    in.Endpoint,
		ParamSchema: in.ParamSchema,
		Description: in.Description,
		Sandbox:     in.Sandbox,
		Image:       in.Image,
		Status:      enum.RunnableEnabled.String(),
		CreatedBy:   in.CreatedBy,
	}
	if err := s.mcps.Create(ctx, &row); err != nil {
		return nil, err
	}
	out := toMcpOut(row)
	return &out, nil
}

// McpUpdate 编辑。**原地生效，不产生新版本**——改完立刻就是网关下次编译时看到的样子。
//
// **fields 里没有 tools / tools_synced_at**：那两列是探测的产物，编辑表单根本不收它们，
// 无脑把 in 的字段全塞进去会把已有的清单清空。改了 endpoint 之后清单可能已经不准了，
// 但清空不如留旧的——留旧的至少能看出"这份是什么时候探的"，用户自己点重新探测。
func (s *McpService) McpUpdate(ctx context.Context, in dto.McpUpdateIn) (*dto.McpOut, error) {
	row, err := s.mustFindMcp(ctx, in.McpNo)
	if err != nil {
		return nil, err
	}
	if err := validateMcpParamSchema(in.ParamSchema); err != nil {
		return nil, err
	}
	if err := s.checkMcpNameFree(ctx, in.Name, in.McpNo); err != nil {
		return nil, err
	}
	if err := s.mcps.UpdateByNo(ctx, in.McpNo, map[string]any{
		"name":         in.Name,
		"endpoint":     in.Endpoint,
		"param_schema": in.ParamSchema,
		"description":  in.Description,
		"sandbox":      in.Sandbox,
		"image":        in.Image,
	}); err != nil {
		return nil, err
	}

	// 更新后的字段就地写回已经查出来的那一行，省一次"改完再查一遍"的往返。
	row.Name = in.Name
	row.Endpoint = in.Endpoint
	row.ParamSchema = in.ParamSchema
	row.Description = in.Description
	row.Sandbox = in.Sandbox
	row.Image = in.Image

	out := toMcpOut(*row)
	return &out, nil
}

// McpDelete 删除。
//
// **被智能体绑定就不让删**，和工具的"直接删、不检查绑定"不一样：工具没了只是那个
// 智能体少一项能力，一台 MCP 没了是**整组工具**一起消失，而系统提示词和技能正文里
// 很可能还写着"用 xxx 工具查"——那样的智能体不是少一项能力，是逻辑上跑不通。
//
// 检查和删除之间没有加锁，理论上存在"检查通过后有人刚好绑上去"的窗口。低频管理操作，
// 不为它引入行锁；真绑上了也只是编译时那组工具展不开（gateway 那边按缺失处理）。
func (s *McpService) McpDelete(ctx context.Context, in dto.McpDeleteIn) error {
	row, err := s.mustFindMcp(ctx, in.McpNo)
	if err != nil {
		return err
	}
	bound, err := s.caps.CountByRef(ctx, enum.RefTypeMcp.String(), row.McpNo)
	if err != nil {
		return err
	}
	if bound > 0 {
		return ErrConflict("「%s」已被 %d 个智能体绑定，请先在这些智能体里解绑再删除", row.Name, bound)
	}
	return s.mcps.DeleteByNo(ctx, in.McpNo)
}

// McpStatusUpdate 启用 / 禁用。禁用只影响下一次编译，在途会话不受影响。
func (s *McpService) McpStatusUpdate(ctx context.Context, in dto.McpStatusUpdateIn) (*dto.McpOut, error) {
	row, err := s.mustFindMcp(ctx, in.McpNo)
	if err != nil {
		return nil, err
	}
	if row.Status != in.Status {
		if err := s.mcps.UpdateByNo(ctx, in.McpNo, map[string]any{"status": in.Status}); err != nil {
			return nil, err
		}
		row.Status = in.Status
	}
	out := toMcpOut(*row)
	return &out, nil
}

// McpProbe 连上 Server 调 tools/list，把结果**整份覆盖**工具缓存。
//
// 整份覆盖而不是合并：这份缓存要如实反映 Server 现在暴露什么，Server 那边删掉一个
// 工具而我们还留着，网关就会把一个不存在的工具声明给模型，模型调了必然失败。
//
// **失败一律不改库**：探测不上就保持上一次的清单——半份新半份旧比整份旧难排查得多，
// 而且"Server 临时挂了"不该让已经在跑的智能体少掉一整组工具。
//
// 这是管理面探测，不是运行时执行；运行时的 tools/call 在 worker 侧。
func (s *McpService) McpProbe(ctx context.Context, in dto.McpProbeIn) (*dto.McpOut, error) {
	row, err := s.mustFindMcp(ctx, in.McpNo)
	if err != nil {
		return nil, err
	}

	tools, err := s.probe.ToolList(ctx, row.Endpoint)
	if err != nil {
		// 400 而不是 5xx：绝大多数情况是这条注册信息填错了（地址不对、Server 没起、
		// 端点不是 streamable HTTP），是用户能改的东西，不是平台故障。
		return nil, ErrInvalid("探测「%s」失败：%v", row.Name, err)
	}

	raw, err := json.Marshal(bean.List[entity.McpTool](tools))
	if err != nil {
		return nil, err
	}
	syncedAt := time.Now()
	if err := s.mcps.UpdateByNo(ctx, in.McpNo, map[string]any{
		"tools":           string(raw),
		"tools_synced_at": syncedAt,
	}); err != nil {
		return nil, err
	}

	row.Tools = string(raw)
	row.ToolsSyncedAt = &syncedAt
	out := toMcpOut(*row)
	return &out, nil
}

// mustFindMcp 查不到就返回 404 业务错误。**状态码由领域层声明**，api / biz 都不做翻译。
func (s *McpService) mustFindMcp(ctx context.Context, mcpNo string) (*entity.Mcp, error) {
	row, err := s.mcps.FindByNo(ctx, mcpNo)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound("MCP 不存在")
	}
	return row, nil
}

// checkMcpNameFree MCP 名全局唯一：网关展开工具时用它做前缀（server.tool），重名的话
// 模型看到两个同名工具、也分不出该调哪台 Server。selfNo 是编辑场景下自己的编号——
// 改别的字段时名字没变，不能把自己判成重名。
func (s *McpService) checkMcpNameFree(ctx context.Context, name, selfNo string) error {
	row, err := s.mcps.FindByName(ctx, name)
	if err != nil {
		return err
	}
	if row != nil && row.McpNo != selfNo {
		return ErrConflict("MCP 名 %q 已被占用", name)
	}
	return nil
}

// validateMcpParamSchema 初始化配置必须是一个 JSON 对象。
//
// 和工具的 validateParamSchema 语义不同所以不复用：那边是交给模型的 function calling
// 入参声明，这边是连接 Server 时透传的配置——两者将来的校验会各自变严（比如这边可能
// 要按 MCP 的配置规范查字段），共用一个函数迟早要拆。留空表示不透传配置，放行。
func validateMcpParamSchema(schema string) error {
	if schema == "" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(schema), &obj); err != nil {
		return ErrInvalid("请求参数格式不是合法的 JSON 对象：%v", err)
	}
	return nil
}

// toMcpOut entity → 领域视图，**就地用 bean**（不进 model/convert，理由见 toToolOut）。
// Tools 在 entity 上是一段 JSON 文本、在 dto 上是解析好的清单，bean 拷不动（dto 那边
// 打了 copier:"-"），所以在 after 里显式解析。
func toMcpOut(m entity.Mcp) dto.McpOut {
	return bean.New[dto.McpOut](m, func(out *dto.McpOut) {
		out.Tools = toMcpToolOutList(m)
	})
}

func toMcpOutList(rows []entity.Mcp) []dto.McpOut {
	return bean.List[dto.McpOut](rows, func(src entity.Mcp, out *dto.McpOut) {
		out.Tools = toMcpToolOutList(src)
	})
}

// toMcpToolOutList 解析工具缓存。**单条缓存坏了不拖垮整个列表**：这是展示用途，
// 按空清单出去、日志里留一条，用户点一次重新探测就修好了。真正的拦截在编译期
// （GatewayService.buildMcpToolSpecs 会直接 400），那里不能装作没看见。
func toMcpToolOutList(m entity.Mcp) []dto.McpToolOut {
	tools, err := entity.UnmarshalMcpTools(m.Tools)
	if err != nil {
		log.Printf("mcp: %s 的工具缓存不是合法 JSON，按空清单展示（重新探测可修复）", m.McpNo)
		tools = nil
	}
	return bean.List[dto.McpToolOut](tools)
}
