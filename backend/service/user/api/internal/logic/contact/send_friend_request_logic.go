// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package contact

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type SendFriendRequestLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewSendFriendRequestLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SendFriendRequestLogic {
	return &SendFriendRequestLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *SendFriendRequestLogic) SendFriendRequest(req *types.SendFriendRequestReq) (resp *types.FriendRequestResponse, err error) {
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
	if err := limitRequests(l.ctx, l.svcCtx.Account, req.UserId); err != nil {
		return nil, err
	}
	applicationID, err := l.svcCtx.Social.Request(l.ctx, id, other, req.Msg)
	if err != nil {
		return nil, err
	}
	return requestVO(applicationID), nil
}
