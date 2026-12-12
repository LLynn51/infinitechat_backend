// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package group

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type SetGroupRoleLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewSetGroupRoleLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SetGroupRoleLogic {
	return &SetGroupRoleLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *SetGroupRoleLogic) SetGroupRole(req *types.SetGroupRoleReq) (resp *types.ActionResponse, err error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, req.OperatorId)
	if err != nil {
		return nil, err
	}
	sid, err := positive(req.SessionId)
	if err != nil {
		return nil, err
	}
	target, err := positive(req.TargetUserId)
	if err != nil {
		return nil, err
	}
	if err := l.svcCtx.Social.SetGroupRole(l.ctx, id, sid, target, req.Role); err != nil {
		return nil, err
	}
	return &types.ActionResponse{Success: true}, nil
}
