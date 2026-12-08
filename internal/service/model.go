package service

import (
	"context"

	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/convert"
	"backend/internal/model/dto"
	"backend/internal/util/bean"
	"backend/internal/util/generateNoUtil"
)

// ModelService 模型的领域逻辑：增删改、启停、设平台默认。
//
// 模型是注册表，不是运行时对象——这里没有"调用模型"这回事，那是网关的事
// （service/gateway.go 的 resolveModel）。本服务只回答"平台上注册了哪些模型、
// 哪些可用、哪个是默认"。
//
// 依赖里的 caps / agents 只用来做删除前的引用检查，不做任何写入——模型域不该改
// 智能体的数据。txm 只有设默认和"首个自动设默认"两处用到，理由见各自的注释。
type ModelService struct {
	models *mapper.ModelMapper
	caps   *mapper.AgentCapabilityMapper
	agents *mapper.AgentMapper
	txm    *mapper.TransactionManager
}

func NewModelService(
	models *mapper.ModelMapper,
	caps *mapper.AgentCapabilityMapper,
	agents *mapper.AgentMapper,
	txm *mapper.TransactionManager,
) *ModelService {
	return &ModelService{models: models, caps: caps, agents: agents, txm: txm}
}

// ModelPage 分页。过滤与翻页全在 SQL 里，这里只负责把行装成视图。
func (s *ModelService) ModelPage(ctx context.Context, in dto.ModelPageIn) (*dto.ModelPageOut, error) {
	rows, total, err := s.models.FindPage(ctx, convert.ToModelPageCondition(in))
	if err != nil {
		return nil, err
	}
	return &dto.ModelPageOut{Items: toModelOutList(rows), Total: total}, nil
}

// ModelEnabledList 可用模型清单，不分页。智能体表单选模型时用它——那个下拉框没有翻页，
// 用分页接口的话第 21 个模型就再也选不到了。**只列 enabled**：禁用的模型即使绑上去，
// 网关转发时也会拒绝。
func (s *ModelService) ModelEnabledList(ctx context.Context) ([]dto.ModelOut, error) {
	rows, err := s.models.FindByStatus(ctx, enum.RunnableEnabled.String())
	if err != nil {
		return nil, err
	}
	return toModelOutList(rows), nil
}

// ModelDetail 详情。
func (s *ModelService) ModelDetail(ctx context.Context, in dto.ModelDetailIn) (*dto.ModelOut, error) {
	row, err := s.mustFindModel(ctx, in.ModelNo)
	if err != nil {
		return nil, err
	}
	out := toModelOut(*row)
	return &out, nil
}

// ModelCreate 新建。默认 enabled——注册进来就是给人用的，不需要额外的"上架"步骤。
//
// **平台上第一个模型自动成为默认模型**：否则一套新部署的环境里 is_default 全是 0，
// 网关的第三级兜底（FindDefaultModel）永远查不到东西，没带 model 的调用一律失败，
// 而现场看不出是"忘了点一下设为默认"。对齐前端 mock 的既有行为。
//
// ⚠ 这里的"是不是第一个"是读后写，并发下两个请求可能都读到 0。所以整段放在事务里，
// 并且先 ClearDefault 再插：ClearDefault 会拿写锁把两个事务串起来，后提交的那个把先
// 提交的默认标记清掉，最坏结果是"默认落在后建的那个模型上"，不会出现两个默认。
// 注册模型是低频管理操作，为它在表上加个部分唯一索引不值当。
func (s *ModelService) ModelCreate(ctx context.Context, in dto.ModelCreateIn) (*dto.ModelOut, error) {
	if err := s.checkModelNameFree(ctx, in.Name, ""); err != nil {
		return nil, err
	}
	row := entity.Model{
		ModelNo:        generateNoUtil.New(enum.NoPrefixModel),
		Name:           in.Name,
		Provider:       in.Provider,
		ModelID:        in.ModelID,
		Endpoint:       in.Endpoint,
		APIKey:         in.ApiKey,
		ContextWindow:  in.ContextWindow,
		SupportsTools:  in.SupportsTools,
		SupportsVision: in.SupportsVision,
		Description:    in.Description,
		Status:         enum.RunnableEnabled.String(),
		CreatedBy:      in.CreatedBy,
	}

	err := s.txm.Do(ctx, func(ctx context.Context) error {
		total, err := s.models.Count(ctx)
		if err != nil {
			return err
		}
		row.IsDefault = total == 0
		if row.IsDefault {
			if err := s.models.ClearDefault(ctx); err != nil {
				return err
			}
		}
		return s.models.Create(ctx, &row)
	})
	if err != nil {
		return nil, err
	}

	out := toModelOut(row)
	return &out, nil
}

// ModelUpdate 编辑。**原地生效，不产生新版本**——改完立刻就是网关下次转发时用的接入信息。
//
// 密钥留空 = 不修改：前端表单里只有掩码，拿不到明文，不给这条路的话每改一次描述都要
// 重新填一遍密钥。所以下面的 fields 是按需拼的，不能无脑把 in 的字段全塞进去。
func (s *ModelService) ModelUpdate(ctx context.Context, in dto.ModelUpdateIn) (*dto.ModelOut, error) {
	row, err := s.mustFindModel(ctx, in.ModelNo)
	if err != nil {
		return nil, err
	}
	if err := s.checkModelNameFree(ctx, in.Name, in.ModelNo); err != nil {
		return nil, err
	}

	fields := map[string]any{
		"name":            in.Name,
		"provider":        in.Provider,
		"model_id":        in.ModelID,
		"endpoint":        in.Endpoint,
		"context_window":  in.ContextWindow,
		"supports_tools":  in.SupportsTools,
		"supports_vision": in.SupportsVision,
		"description":     in.Description,
	}
	if in.ApiKey != "" {
		fields["api_key"] = in.ApiKey
	}
	if err := s.models.UpdateByNo(ctx, in.ModelNo, fields); err != nil {
		return nil, err
	}

	// 更新后的字段就地写回已经查出来的那一行，省一次"改完再查一遍"的往返。
	row.Name = in.Name
	row.Provider = in.Provider
	row.ModelID = in.ModelID
	row.Endpoint = in.Endpoint
	row.ContextWindow = in.ContextWindow
	row.SupportsTools = in.SupportsTools
	row.SupportsVision = in.SupportsVision
	row.Description = in.Description
	if in.ApiKey != "" {
		row.APIKey = in.ApiKey
	}

	out := toModelOut(*row)
	return &out, nil
}

// ModelDelete 删除。
//
// 和工具的"直接删、不检查绑定"**不一样**，这里有两道拦截，都是能力层负责人定的：
//
//  1. 平台默认模型不让删：删掉之后网关的第三级兜底落空，所有没指定 model 的调用会全部
//     失败，而现场只看得到一句"没有可用的模型"。
//  2. 被智能体引用就不让删：模型不像工具——工具没了只是少一项能力，模型没了智能体直接
//     跑不起来。查两处引用：ap_agent.model_no（智能体的默认模型）和
//     ap_agent_capability 里 ref_type=model 的行（智能体的可用模型白名单）。
//
// 两道检查和删除之间没有加锁，理论上存在"检查通过后有人刚好绑上去"的窗口。低频管理
// 操作，不为它引入行锁；真绑上了也只是那个智能体调用时报模型不存在。
func (s *ModelService) ModelDelete(ctx context.Context, in dto.ModelDeleteIn) error {
	row, err := s.mustFindModel(ctx, in.ModelNo)
	if err != nil {
		return err
	}
	if row.IsDefault {
		return ErrConflict("「%s」是平台默认模型，请先把默认设到别的模型上再删除", row.Name)
	}
	if err := s.checkModelUnreferenced(ctx, *row, "删除"); err != nil {
		return err
	}
	return s.models.DeleteByNo(ctx, in.ModelNo)
}

// ModelStatusUpdate 启用 / 禁用。禁用只影响下一次请求，在途会话不受影响。
//
// **平台默认模型不让禁用**：GatewayMapper.FindDefaultModel 的条件里带着
// status = 'enabled'，禁用等于把兜底抽掉，效果和删掉一样，只是表里那行还在。
func (s *ModelService) ModelStatusUpdate(ctx context.Context, in dto.ModelStatusUpdateIn) (*dto.ModelOut, error) {
	row, err := s.mustFindModel(ctx, in.ModelNo)
	if err != nil {
		return nil, err
	}
	if row.IsDefault && in.Status == enum.RunnableDisabled.String() {
		return nil, ErrConflict("「%s」是平台默认模型，请先把默认设到别的模型上再禁用", row.Name)
	}
	if row.Status != in.Status {
		if err := s.models.UpdateByNo(ctx, in.ModelNo, map[string]any{"status": in.Status}); err != nil {
			return nil, err
		}
		row.Status = in.Status
	}
	out := toModelOut(*row)
	return &out, nil
}

// ModelSetDefault 设为平台默认。全局只有一个，所以是"先清后设"两步。
//
// **两步必须同事务**：分两次提交的话，中间那一瞬平台上一个默认模型都没有，落在这个
// 窗口里的调用会拿不到兜底模型而失败。
//
// 只有 enabled 的模型能当默认：默认模型是"没人指定时用哪个"，禁用的模型永远轮不到
// （FindDefaultModel 带 status = 'enabled'），设上去等于平台没有默认。前端也只在
// status === 'enabled' 时才显示这个按钮（src/pages/model/list/config.tsx）。
func (s *ModelService) ModelSetDefault(ctx context.Context, in dto.ModelSetDefaultIn) (*dto.ModelOut, error) {
	row, err := s.mustFindModel(ctx, in.ModelNo)
	if err != nil {
		return nil, err
	}
	if row.Status != enum.RunnableEnabled.String() {
		return nil, ErrConflict("「%s」已被禁用，请先启用再设为平台默认", row.Name)
	}
	if row.IsDefault {
		out := toModelOut(*row)
		return &out, nil
	}

	err = s.txm.Do(ctx, func(ctx context.Context) error {
		if err := s.models.ClearDefault(ctx); err != nil {
			return err
		}
		return s.models.UpdateByNo(ctx, in.ModelNo, map[string]any{"is_default": true})
	})
	if err != nil {
		return nil, err
	}

	row.IsDefault = true
	out := toModelOut(*row)
	return &out, nil
}

// mustFindModel 查不到就返回 404 业务错误。**状态码由领域层声明**，api / biz 都不做翻译。
func (s *ModelService) mustFindModel(ctx context.Context, modelNo string) (*entity.Model, error) {
	row, err := s.models.FindByNo(ctx, modelNo)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound("模型不存在")
	}
	return row, nil
}

// checkModelNameFree 模型名全局唯一：调用方在请求体 model 字段里写的就是它，重名的话
// 网关不知道该转给谁。selfNo 是编辑场景下自己的编号——改别的字段时名字没变，不能把
// 自己判成重名。
func (s *ModelService) checkModelNameFree(ctx context.Context, name, selfNo string) error {
	row, err := s.models.FindByName(ctx, name)
	if err != nil {
		return err
	}
	if row != nil && row.ModelNo != selfNo {
		return ErrConflict("模型名 %q 已被占用", name)
	}
	return nil
}

// checkModelUnreferenced 还有智能体在用这个模型就拦下。action 是动作名，拼进提示里。
func (s *ModelService) checkModelUnreferenced(ctx context.Context, row entity.Model, action string) error {
	// 先查白名单绑定：它走 idx_ap_agent_capability_ref_type_ref_no，比下面那条扫表便宜。
	bound, err := s.caps.CountByRef(ctx, enum.RefTypeModel.String(), row.ModelNo)
	if err != nil {
		return err
	}
	if bound > 0 {
		return ErrConflict("「%s」已被 %d 个智能体绑定，请先解绑再%s", row.Name, bound, action)
	}

	used, err := s.agents.CountByModelNo(ctx, row.ModelNo)
	if err != nil {
		return err
	}
	if used > 0 {
		return ErrConflict("「%s」是 %d 个智能体的默认模型，请先改掉再%s", row.Name, used, action)
	}
	return nil
}

// toModelOut entity → 领域视图，**就地用 bean**（不进 model/convert，理由见 toToolOut）。
//
// ⚠ 唯一一个不同名的字段是密钥：entity.Model.APIKey 是明文，ModelOut.ApiKeyMasked 是掩码。
// bean 拷不上（名字不同），所以在 after 里显式做掩码——这正好是想要的：明文字段永远
// 拷不进 Out，哪天有人手滑给 Out 加个 APIKey 字段，才会被这里的显式赋值挡住。
func toModelOut(m entity.Model) dto.ModelOut {
	return bean.New[dto.ModelOut](m, func(out *dto.ModelOut) {
		out.ApiKeyMasked = maskAPIKey(m.APIKey)
	})
}

func toModelOutList(rows []entity.Model) []dto.ModelOut {
	return bean.List[dto.ModelOut](rows, func(src entity.Model, out *dto.ModelOut) {
		out.ApiKeyMasked = maskAPIKey(src.APIKey)
	})
}

// maskAPIKey 密钥掩码：固定 8 个圆点 + 后四位，格式对齐前端 src/service/model.ts 的 mask。
//
// **点数固定，不随密钥长度变**——按原长打点等于把密钥长度也一起告诉了看得见列表的人，
// 那是白送的一条爆破信息。四位以内的（多半是占位符或测试值）整个盖掉。
func maskAPIKey(key string) string {
	const dots = "••••••••"
	if len(key) <= 4 {
		return "••••"
	}
	return dots + key[len(key)-4:]
}
