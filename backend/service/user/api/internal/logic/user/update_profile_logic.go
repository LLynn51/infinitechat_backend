// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateProfileLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateProfileLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateProfileLogic {
	return &UpdateProfileLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateProfileLogic) UpdateProfile(req *types.UpdateProfileRequest) (resp *types.UserInfoResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	id, err := actor(l.ctx, "")
	if err != nil {
		return nil, err
	}
	result, err := l.svcCtx.Account.UpdateProfile(l.ctx, id, req.Nickname, req.Description, req.Gender)
	if err != nil {
		return nil, err
	}
	return userResponse(result), nil
}
