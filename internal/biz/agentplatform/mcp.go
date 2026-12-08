package agentplatform

import (
	"context"

	"backend/internal/model/convert"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/service"
)

type McpBiz struct {
	mcps *service.McpService
}

func NewMcpBiz(mcps *service.McpService) *McpBiz {
	return &McpBiz{mcps: mcps}
}

// McpPage MCP 列表分页。
//
// biz 里只有编排：req → In、调 service、Out → Resp，**没有一行字段赋值**——
// 赋值全在 convert 里。
func (b *McpBiz) McpPage(ctx context.Context, r req.McpPageReq) (*resp.McpPage, error) {
	out, err := b.mcps.McpPage(ctx, convert.ToMcpPageIn(r))
	if err != nil {
		return nil, err
	}
	page := resp.NewPage(convert.ToMcpRespList(out.Items), out.Total, r.PageNum, r.PageSize)
	return &page, nil
}

// McpEnabledList 可用 MCP 清单，无入参、不分页；智能体表单勾选、技能声明依赖时用。
func (b *McpBiz) McpEnabledList(ctx context.Context) ([]resp.McpResp, error) {
	out, err := b.mcps.McpEnabledList(ctx)
	if err != nil {
		return nil, err
	}
	return convert.ToMcpRespList(out), nil
}

func (b *McpBiz) McpDetail(ctx context.Context, r req.McpDetailReq) (resp.McpResp, error) {
	out, err := b.mcps.McpDetail(ctx, convert.ToMcpDetailIn(r))
	if err != nil {
		return resp.McpResp{}, err
	}
	return convert.ToMcpResp(*out), nil
}

// McpCreate 新建。CreatedBy 由 convert 兜底成 enum.SystemUser，前端不传——理由同 ToolCreate。
func (b *McpBiz) McpCreate(ctx context.Context, r req.McpCreateReq) (resp.McpResp, error) {
	out, err := b.mcps.McpCreate(ctx, convert.ToMcpCreateIn(r))
	if err != nil {
		return resp.McpResp{}, err
	}
	return convert.ToMcpResp(*out), nil
}

func (b *McpBiz) McpUpdate(ctx context.Context, r req.McpUpdateReq) (resp.McpResp, error) {
	out, err := b.mcps.McpUpdate(ctx, convert.ToMcpUpdateIn(r))
	if err != nil {
		return resp.McpResp{}, err
	}
	return convert.ToMcpResp(*out), nil
}

func (b *McpBiz) McpDelete(ctx context.Context, r req.McpDeleteReq) error {
	return b.mcps.McpDelete(ctx, convert.ToMcpDeleteIn(r))
}

func (b *McpBiz) McpStatusUpdate(ctx context.Context, r req.McpStatusUpdateReq) (resp.McpResp, error) {
	out, err := b.mcps.McpStatusUpdate(ctx, convert.ToMcpStatusUpdateIn(r))
	if err != nil {
		return resp.McpResp{}, err
	}
	return convert.ToMcpResp(*out), nil
}

// McpProbe 重新探测工具清单。返回整份新状态，前端拿它直接刷新详情页。
func (b *McpBiz) McpProbe(ctx context.Context, r req.McpProbeReq) (resp.McpResp, error) {
	out, err := b.mcps.McpProbe(ctx, convert.ToMcpProbeIn(r))
	if err != nil {
		return resp.McpResp{}, err
	}
	return convert.ToMcpResp(*out), nil
}
