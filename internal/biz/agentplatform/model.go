package agentplatform

import (
	"context"

	"backend/internal/model/convert"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/service"
)

type ModelBiz struct {
	models *service.ModelService
}

func NewModelBiz(models *service.ModelService) *ModelBiz {
	return &ModelBiz{models: models}
}

// ModelPage 模型列表分页。
//
// biz 里只有编排：req → In、调 service、Out → Resp，**没有一行字段赋值**——
// 赋值全在 convert 里。
func (b *ModelBiz) ModelPage(ctx context.Context, r req.ModelPageReq) (*resp.ModelPage, error) {
	out, err := b.models.ModelPage(ctx, convert.ToModelPageIn(r))
	if err != nil {
		return nil, err
	}
	page := resp.NewPage(convert.ToModelRespList(out.Items), out.Total, r.PageNum, r.PageSize)
	return &page, nil
}

// ModelEnabledList 可用模型清单，无入参、不分页，智能体表单选模型时用。
func (b *ModelBiz) ModelEnabledList(ctx context.Context) ([]resp.ModelResp, error) {
	out, err := b.models.ModelEnabledList(ctx)
	if err != nil {
		return nil, err
	}
	return convert.ToModelRespList(out), nil
}

func (b *ModelBiz) ModelDetail(ctx context.Context, r req.ModelDetailReq) (resp.ModelResp, error) {
	out, err := b.models.ModelDetail(ctx, convert.ToModelDetailIn(r))
	if err != nil {
		return resp.ModelResp{}, err
	}
	return convert.ToModelResp(*out), nil
}

// ModelCreate 新建。CreatedBy 由 convert 兜底成 enum.SystemUser，前端不传——理由同 ToolCreate。
func (b *ModelBiz) ModelCreate(ctx context.Context, r req.ModelCreateReq) (resp.ModelResp, error) {
	out, err := b.models.ModelCreate(ctx, convert.ToModelCreateIn(r))
	if err != nil {
		return resp.ModelResp{}, err
	}
	return convert.ToModelResp(*out), nil
}

func (b *ModelBiz) ModelUpdate(ctx context.Context, r req.ModelUpdateReq) (resp.ModelResp, error) {
	out, err := b.models.ModelUpdate(ctx, convert.ToModelUpdateIn(r))
	if err != nil {
		return resp.ModelResp{}, err
	}
	return convert.ToModelResp(*out), nil
}

func (b *ModelBiz) ModelDelete(ctx context.Context, r req.ModelDeleteReq) error {
	return b.models.ModelDelete(ctx, convert.ToModelDeleteIn(r))
}

func (b *ModelBiz) ModelStatusUpdate(ctx context.Context, r req.ModelStatusUpdateReq) (resp.ModelResp, error) {
	out, err := b.models.ModelStatusUpdate(ctx, convert.ToModelStatusUpdateIn(r))
	if err != nil {
		return resp.ModelResp{}, err
	}
	return convert.ToModelResp(*out), nil
}

func (b *ModelBiz) ModelSetDefault(ctx context.Context, r req.ModelSetDefaultReq) (resp.ModelResp, error) {
	out, err := b.models.ModelSetDefault(ctx, convert.ToModelSetDefaultIn(r))
	if err != nil {
		return resp.ModelResp{}, err
	}
	return convert.ToModelResp(*out), nil
}
