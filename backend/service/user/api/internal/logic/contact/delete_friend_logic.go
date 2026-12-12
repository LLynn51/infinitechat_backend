// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package contact

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteFriendLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewDeleteFriendLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteFriendLogic {
	return &DeleteFriendLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *DeleteFriendLogic) DeleteFriend(req *types.FriendActionReq) (resp *types.ActionResponse, err error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable
	}
	id, err := self(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	other, err := positiveID(req.ReceiveuserId)
	if err != nil {
		return nil, err
	}
	if err := l.svcCtx.Social.SetRelation(l.ctx, id, other, 2); err != nil {
		return nil, err
	}
	return &types.ActionResponse{Success: true}, nil
}
