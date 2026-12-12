// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package group

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type KickGroupMembersLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewKickGroupMembersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *KickGroupMembersLogic {
	return &KickGroupMembersLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *KickGroupMembersLogic) KickGroupMembers(req *types.KickGroupMembersRequest) (resp *types.GroupBatchVO, err error) {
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
	members, err := ids(req.MemberIds)
	if err != nil {
		return nil, err
	}
	result, err := l.svcCtx.Social.KickGroup(l.ctx, id, sid, members)
	if err != nil {
		return nil, err
	}
	return batchVO(result), nil
}
