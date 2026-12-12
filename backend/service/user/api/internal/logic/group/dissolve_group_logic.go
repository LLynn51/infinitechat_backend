// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package group

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type DissolveGroupLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewDissolveGroupLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DissolveGroupLogic {
	return &DissolveGroupLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *DissolveGroupLogic) DissolveGroup(req *types.GroupExitRequest) (resp *types.ActionResponse, err error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	sid, err := positive(req.SessionId)
	if err != nil {
		return nil, err
	}
	if err := l.svcCtx.Social.DissolveGroup(l.ctx, id, sid); err != nil {
		return nil, err
	}
	return &types.ActionResponse{Success: true}, nil
}
