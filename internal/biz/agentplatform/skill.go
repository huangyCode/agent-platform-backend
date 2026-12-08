package agentplatform

import (
	"context"

	"backend/internal/model/convert"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/service"
)

type SkillBiz struct {
	skills *service.SkillService
}

func NewSkillBiz(skills *service.SkillService) *SkillBiz {
	return &SkillBiz{skills: skills}
}

// SkillPage 技能列表分页。
//
// biz 里只有编排：req → In、调 service、Out → Resp，**没有一行字段赋值**——
// 赋值全在 convert 里。
func (b *SkillBiz) SkillPage(ctx context.Context, r req.SkillPageReq) (*resp.SkillPage, error) {
	out, err := b.skills.SkillPage(ctx, convert.ToSkillPageIn(r))
	if err != nil {
		return nil, err
	}
	page := resp.NewPage(convert.ToSkillRespList(out.Items), out.Total, r.PageNum, r.PageSize)
	return &page, nil
}

// SkillEnabledList 可用技能清单，无入参、不分页，智能体表单勾选时用。
func (b *SkillBiz) SkillEnabledList(ctx context.Context) ([]resp.SkillResp, error) {
	out, err := b.skills.SkillEnabledList(ctx)
	if err != nil {
		return nil, err
	}
	return convert.ToSkillRespList(out), nil
}

func (b *SkillBiz) SkillDetail(ctx context.Context, r req.SkillDetailReq) (resp.SkillResp, error) {
	out, err := b.skills.SkillDetail(ctx, convert.ToSkillDetailIn(r))
	if err != nil {
		return resp.SkillResp{}, err
	}
	return convert.ToSkillResp(*out), nil
}

func (b *SkillBiz) SkillContent(ctx context.Context, r req.SkillContentReq) (resp.SkillContentResp, error) {
	out, err := b.skills.SkillContent(ctx, convert.ToSkillContentIn(r))
	if err != nil {
		return resp.SkillContentResp{}, err
	}
	return convert.ToSkillContentResp(*out), nil
}

// SkillCreate 新建。CreatedBy 由 convert 兜底成 enum.SystemUser，前端不传——理由同 ToolCreate。
func (b *SkillBiz) SkillCreate(ctx context.Context, r req.SkillCreateReq) (resp.SkillResp, error) {
	out, err := b.skills.SkillCreate(ctx, convert.ToSkillCreateIn(r))
	if err != nil {
		return resp.SkillResp{}, err
	}
	return convert.ToSkillResp(*out), nil
}

func (b *SkillBiz) SkillUpdate(ctx context.Context, r req.SkillUpdateReq) (resp.SkillResp, error) {
	out, err := b.skills.SkillUpdate(ctx, convert.ToSkillUpdateIn(r))
	if err != nil {
		return resp.SkillResp{}, err
	}
	return convert.ToSkillResp(*out), nil
}

func (b *SkillBiz) SkillDelete(ctx context.Context, r req.SkillDeleteReq) error {
	return b.skills.SkillDelete(ctx, convert.ToSkillDeleteIn(r))
}

func (b *SkillBiz) SkillStatusUpdate(ctx context.Context, r req.SkillStatusUpdateReq) (resp.SkillResp, error) {
	out, err := b.skills.SkillStatusUpdate(ctx, convert.ToSkillStatusUpdateIn(r))
	if err != nil {
		return resp.SkillResp{}, err
	}
	return convert.ToSkillResp(*out), nil
}
