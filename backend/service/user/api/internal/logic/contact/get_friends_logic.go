// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package contact

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetFriendsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetFriendsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetFriendsLogic {
	return &GetFriendsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetFriendsLogic) GetFriends(req *types.GetFriendsReq) (resp *types.FriendPage, err error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable
	}
	id, err := self(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	result, err := l.svcCtx.Social.Friends(l.ctx, id, int(req.PageNum), int(req.PageSize), req.Key)
	if err != nil {
		return nil, err
	}
	return friendsVO(result), nil
}
