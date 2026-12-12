package logic

import (
	"context"

	"backend/service/user/rpc/internal/svc"
	"backend/service/user/rpc/user"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetUserInfoLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetUserInfoLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetUserInfoLogic {
	return &GetUserInfoLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetUserInfoLogic) GetUserInfo(in *user.UserIdReq) (*user.UserInfoResp, error) {
	if l.svcCtx.DB == nil {
		return nil, unavailable()
	}
	items, err := infos(l.ctx, l.svcCtx.DB, []int64{in.UserId})
	if err != nil {
		return nil, err
	}
	if len(items) != 1 {
		return nil, notFound()
	}
	return &user.UserInfoResp{UserId: items[0].UserId, Nickname: items[0].Nickname, Avatar: items[0].Avatar}, nil
}
