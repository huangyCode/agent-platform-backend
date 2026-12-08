package service

import (
	"context"
	"encoding/json"

	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/convert"
	"backend/internal/model/dto"
	"backend/internal/util/bean"
	"backend/internal/util/generateNoUtil"
)

// ToolService 工具的领域逻辑：增删改、启停。
//
// 工具是注册表，不是运行时对象——这里没有"调用工具"这回事，那是网关和运行时的事。
// 本服务只回答"平台上注册了哪些工具、哪些是可用的"。
type ToolService struct {
	tools *mapper.ToolMapper
}

func NewToolService(tools *mapper.ToolMapper) *ToolService {
	return &ToolService{tools: tools}
}

// ToolPage 分页。过滤与翻页全在 SQL 里，这里只负责把行装成视图。
func (s *ToolService) ToolPage(ctx context.Context, in dto.ToolPageIn) (*dto.ToolPageOut, error) {
	rows, total, err := s.tools.FindPage(ctx, convert.ToToolPageCondition(in))
	if err != nil {
		return nil, err
	}
	return &dto.ToolPageOut{Items: toToolOutList(rows), Total: total}, nil
}

// ToolEnabledList 可用工具清单，不分页。
//
// 智能体表单勾选工具时用它：那个列表没有翻页，用分页接口的话第 21 个工具就再也
// 选不到了。**只列 enabled**——禁用的工具即使绑上去，网关下次编译时也不会注入。
func (s *ToolService) ToolEnabledList(ctx context.Context) ([]dto.ToolOut, error) {
	rows, err := s.tools.FindByStatus(ctx, enum.RunnableEnabled.String())
	if err != nil {
		return nil, err
	}
	return toToolOutList(rows), nil
}

// ToolDetail 详情。
func (s *ToolService) ToolDetail(ctx context.Context, in dto.ToolDetailIn) (*dto.ToolOut, error) {
	row, err := s.mustFindTool(ctx, in.ToolNo)
	if err != nil {
		return nil, err
	}
	out := toToolOut(*row)
	return &out, nil
}

// ToolCreate 新建。默认 enabled——注册进来就是给人用的，不需要额外的"上架"步骤
// （前端也没有这个概念，见 src/service/tool.ts 的 create）。
func (s *ToolService) ToolCreate(ctx context.Context, in dto.ToolCreateIn) (*dto.ToolOut, error) {
	if err := validateParamSchema(in.ParamSchema); err != nil {
		return nil, err
	}
	if err := s.checkToolNameFree(ctx, in.Name, ""); err != nil {
		return nil, err
	}
	row := entity.Tool{
		ToolNo:      generateNoUtil.New(enum.NoPrefixTool),
		Name:        in.Name,
		Endpoint:    in.Endpoint,
		ParamSchema: in.ParamSchema,
		Description: in.Description,
		Sandbox:     in.Sandbox,
		Image:       in.Image,
		SideEffect:  in.SideEffect,
		ToolType:    "http",
		Status:      enum.RunnableEnabled.String(),
		CreatedBy:   in.CreatedBy,
	}
	if err := s.tools.Create(ctx, &row); err != nil {
		return nil, err
	}
	out := toToolOut(row)
	return &out, nil
}

// ToolUpdate 编辑。**原地生效，不产生新版本**——改完立刻就是网关下次编译时看到的样子。
func (s *ToolService) ToolUpdate(ctx context.Context, in dto.ToolUpdateIn) (*dto.ToolOut, error) {
	row, err := s.mustFindTool(ctx, in.ToolNo)
	if err != nil {
		return nil, err
	}
	if err := validateParamSchema(in.ParamSchema); err != nil {
		return nil, err
	}
	if err := s.checkToolNameFree(ctx, in.Name, in.ToolNo); err != nil {
		return nil, err
	}
	if err := s.tools.UpdateByNo(ctx, in.ToolNo, map[string]any{
		"name":         in.Name,
		"endpoint":     in.Endpoint,
		"param_schema": in.ParamSchema,
		"description":  in.Description,
		"sandbox":      in.Sandbox,
		"image":        in.Image,
		"side_effect":  in.SideEffect,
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
	row.SideEffect = in.SideEffect

	out := toToolOut(*row)
	return &out, nil
}

// ToolDelete 删除。
//
// **不检查是否已被智能体绑定**，直接删——这是产品上定下来的：前端的确认框写的就是
// 「已绑定它的智能体会少掉这项能力，此操作不可撤销」（src/pages/tool/list/index.tsx）。
// ⚠ ap_agent_capability 落地后，这里会留下指向已删工具的悬空绑定行。要么在这里顺手
// 清掉那些行（同一事务），要么由网关编译时忽略查不到的编号——**agent 改造时一并定**。
func (s *ToolService) ToolDelete(ctx context.Context, in dto.ToolDeleteIn) error {
	if _, err := s.mustFindTool(ctx, in.ToolNo); err != nil {
		return err
	}
	return s.tools.DeleteByNo(ctx, in.ToolNo)
}

// ToolStatusUpdate 启用 / 禁用。禁用只影响下一次编译，在途会话不受影响。
func (s *ToolService) ToolStatusUpdate(ctx context.Context, in dto.ToolStatusUpdateIn) (*dto.ToolOut, error) {
	row, err := s.mustFindTool(ctx, in.ToolNo)
	if err != nil {
		return nil, err
	}
	if row.Status != in.Status {
		if err := s.tools.UpdateByNo(ctx, in.ToolNo, map[string]any{"status": in.Status}); err != nil {
			return nil, err
		}
		row.Status = in.Status
	}
	out := toToolOut(*row)
	return &out, nil
}

// mustFindTool 查不到就返回 404 业务错误。**状态码由领域层声明**，api / biz 都不做翻译。
func (s *ToolService) mustFindTool(ctx context.Context, toolNo string) (*entity.Tool, error) {
	row, err := s.tools.FindByNo(ctx, toolNo)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound("工具不存在")
	}
	return row, nil
}

// checkToolNameFree 工具名全局唯一：重名会让模型无法区分该调哪个。
// selfNo 是编辑场景下自己的编号——改别的字段时名字没变，不能把自己判成重名。
func (s *ToolService) checkToolNameFree(ctx context.Context, name, selfNo string) error {
	row, err := s.tools.FindByName(ctx, name)
	if err != nil {
		return err
	}
	if row != nil && row.ToolNo != selfNo {
		return ErrConflict("工具名 %q 已被占用", name)
	}
	return nil
}

// validateParamSchema 参数格式必须是一个 JSON 对象。
//
// 这段文本要交给运行时做 function calling 的入参声明，存进去才发现不合法的话，报错会
// 推迟到智能体真正被调用的时候——那时候现场只有一句模型调用失败，很难联想到是某个
// 工具的 schema 写错了。
//
// ⚠ 这里比前端**严一格**：前端只做 JSON.parse（src/pages/tool/list/ToolFormDialog.tsx），
// `123`、`"abc"` 这种合法 JSON 但不是对象的也能过。JSON Schema 必须是对象，所以后端
// 卡在对象上；前端那道校验也该跟着收紧，否则会出现"前端放行、后端打回"。
// 留空表示不声明入参（无参工具），放行。
func validateParamSchema(schema string) error {
	if schema == "" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(schema), &obj); err != nil {
		return ErrInvalid("请求参数格式不是合法的 JSON 对象：%v", err)
	}
	return nil
}

// toToolOut entity → 领域视图，**就地用 bean**（不进 model/convert：那个包是 req/resp/dto
// 边界的转换，entity → dto 这一步在 service 内部完成，见开发规范 §三）。字段全部同名。
func toToolOut(t entity.Tool) dto.ToolOut {
	return bean.New[dto.ToolOut](t)
}

func toToolOutList(rows []entity.Tool) []dto.ToolOut {
	return bean.List[dto.ToolOut](rows)
}
