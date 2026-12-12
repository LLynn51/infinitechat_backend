// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdatePasswordLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdatePasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdatePasswordLogic {
	return &UpdatePasswordLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdatePasswordLogic) UpdatePassword(req *types.UserUpdateRequest) (resp *types.ActionResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	if err := l.svcCtx.Account.ResetPassword(l.ctx, req.Account, req.Password, req.ConfirmPassword, req.Code); err != nil {
		return nil, err
	}
	return &types.ActionResponse{Success: true}, nil
}
