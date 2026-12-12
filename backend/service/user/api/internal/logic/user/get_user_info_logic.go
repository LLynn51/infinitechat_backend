// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetUserInfoLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetUserInfoLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetUserInfoLogic {
	return &GetUserInfoLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetUserInfoLogic) GetUserInfo(req *types.UserIdRequest) (resp *types.UserInfoResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	result, err := l.svcCtx.Account.GetUser(l.ctx, id)
	if err != nil {
		return nil, err
	}
	return userResponse(result), nil
}
