package agentplatform

import (
	"context"

	"backend/internal/model/convert"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/service"
)

type ToolBiz struct {
	tools *service.ToolService
}

func NewToolBiz(tools *service.ToolService) *ToolBiz {
	return &ToolBiz{tools: tools}
}

// ToolPage 工具列表分页。
//
// biz 里只有编排：req → In、调 service、Out → Resp，**没有一行字段赋值**——
// 赋值全在 convert 里。
func (b *ToolBiz) ToolPage(ctx context.Context, r req.ToolPageReq) (*resp.ToolPage, error) {
	out, err := b.tools.ToolPage(ctx, convert.ToToolPageIn(r))
	if err != nil {
		return nil, err
	}
	page := resp.NewPage(convert.ToToolRespList(out.Items), out.Total, r.PageNum, r.PageSize)
	return &page, nil
}

// ToolEnabledList 可用工具清单，无入参、不分页，智能体表单勾选时用。
func (b *ToolBiz) ToolEnabledList(ctx context.Context) ([]resp.ToolResp, error) {
	out, err := b.tools.ToolEnabledList(ctx)
	if err != nil {
		return nil, err
	}
	return convert.ToToolRespList(out), nil
}

func (b *ToolBiz) ToolDetail(ctx context.Context, r req.ToolDetailReq) (resp.ToolResp, error) {
	out, err := b.tools.ToolDetail(ctx, convert.ToToolDetailIn(r))
	if err != nil {
		return resp.ToolResp{}, err
	}
	return convert.ToToolResp(*out), nil
}

// ToolCreate 新建。CreatedBy 现在是 req 的字段，不是登录用户对象——理由同 AgentCreate。
func (b *ToolBiz) ToolCreate(ctx context.Context, r req.ToolCreateReq) (resp.ToolResp, error) {
	out, err := b.tools.ToolCreate(ctx, convert.ToToolCreateIn(r))
	if err != nil {
		return resp.ToolResp{}, err
	}
	return convert.ToToolResp(*out), nil
}

func (b *ToolBiz) ToolUpdate(ctx context.Context, r req.ToolUpdateReq) (resp.ToolResp, error) {
	out, err := b.tools.ToolUpdate(ctx, convert.ToToolUpdateIn(r))
	if err != nil {
		return resp.ToolResp{}, err
	}
	return convert.ToToolResp(*out), nil
}

func (b *ToolBiz) ToolDelete(ctx context.Context, r req.ToolDeleteReq) error {
	return b.tools.ToolDelete(ctx, convert.ToToolDeleteIn(r))
}

func (b *ToolBiz) ToolStatusUpdate(ctx context.Context, r req.ToolStatusUpdateReq) (resp.ToolResp, error) {
	out, err := b.tools.ToolStatusUpdate(ctx, convert.ToToolStatusUpdateIn(r))
	if err != nil {
		return resp.ToolResp{}, err
	}
	return convert.ToToolResp(*out), nil
}
