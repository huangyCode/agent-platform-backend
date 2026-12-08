// Package agentplatform 是智能体平台域的 biz 层：接口编排。
// 分层职责见 docs/开发规范/后端Go开发规范.md §一。
package agentplatform

import (
	"context"

	"backend/internal/model/convert"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/service"
)

type AgentBiz struct {
	agents *service.AgentService
}

func NewAgentBiz(agents *service.AgentService) *AgentBiz {
	return &AgentBiz{agents: agents}
}

// AgentPage 智能体列表分页。
//
// biz 里只有编排：req → In、调 service、Out → Resp，**没有一行字段赋值**——
// 赋值全在 convert 里，等条件长到十几个（列表接口一定会）这里才读得下去。
func (b *AgentBiz) AgentPage(ctx context.Context, r req.AgentPageReq) (*resp.AgentPage, error) {
	out, err := b.agents.AgentPage(ctx, convert.ToAgentPageIn(r))
	if err != nil {
		return nil, err
	}
	page := resp.NewPage(convert.ToAgentPageResp(out.Items), out.Total, r.PageNum, r.PageSize)
	return &page, nil
}

func (b *AgentBiz) AgentDetail(ctx context.Context, r req.AgentDetailReq) (resp.AgentResp, error) {
	out, err := b.agents.AgentDetail(ctx, convert.ToAgentDetailIn(r))
	if err != nil {
		return resp.AgentResp{}, err
	}
	return convert.ToAgentResp(*out), nil
}

// AgentCreate 新建。
//
// **CreatedBy 现在是 req 的字段，不是登录用户对象**——本项目目前不做鉴权（见
// internal/api/agentplatform/agent_api.go 的注释），等 user 服务接进来再改成
// `AgentCreate(ctx, u *entity.User, r ...)` 这套「api 只传登录用户对象，派生计算在 biz」的写法。
func (b *AgentBiz) AgentCreate(ctx context.Context, r req.AgentCreateReq) (resp.AgentResp, error) {
	out, err := b.agents.AgentCreate(ctx, convert.ToAgentCreateIn(r))
	if err != nil {
		return resp.AgentResp{}, err
	}
	return convert.ToAgentResp(*out), nil
}

func (b *AgentBiz) AgentUpdate(ctx context.Context, r req.AgentUpdateReq) (resp.AgentResp, error) {
	out, err := b.agents.AgentUpdate(ctx, convert.ToAgentUpdateIn(r))
	if err != nil {
		return resp.AgentResp{}, err
	}
	return convert.ToAgentResp(*out), nil
}

func (b *AgentBiz) AgentDelete(ctx context.Context, r req.AgentDeleteReq) error {
	return b.agents.AgentDelete(ctx, convert.ToAgentDeleteIn(r))
}

func (b *AgentBiz) AgentStatusUpdate(ctx context.Context, r req.AgentStatusUpdateReq) (resp.AgentResp, error) {
	out, err := b.agents.AgentStatusUpdate(ctx, convert.ToAgentStatusUpdateIn(r))
	if err != nil {
		return resp.AgentResp{}, err
	}
	return convert.ToAgentResp(*out), nil
}

func (b *AgentBiz) AgentCopy(ctx context.Context, r req.AgentCopyReq) (resp.AgentResp, error) {
	out, err := b.agents.AgentCopy(ctx, convert.ToAgentCopyIn(r))
	if err != nil {
		return resp.AgentResp{}, err
	}
	return convert.ToAgentResp(*out), nil
}
