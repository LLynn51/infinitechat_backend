// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package group

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type InviteGroupLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewInviteGroupLogic(ctx context.Context, svcCtx *svc.ServiceContext) *InviteGroupLogic {
	return &InviteGroupLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *InviteGroupLogic) InviteGroup(req *types.InviteGroupRequest) (resp *types.GroupBatchVO, err error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, req.InviterId)
	if err != nil {
		return nil, err
	}
	sid, err := positive(req.SessionId)
	if err != nil {
		return nil, err
	}
	members, err := ids(req.InviteeIds)
	if err != nil {
		return nil, err
	}
	result, err := l.svcCtx.Social.InviteGroup(l.ctx, id, sid, members)
	if err != nil {
		return nil, err
	}
	return batchVO(result), nil
}
