// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type LoginPasswordLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLoginPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginPasswordLogic {
	return &LoginPasswordLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *LoginPasswordLogic) LoginPassword(req *types.LoginPasswordRequest) (resp *types.LoginResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	result, err := l.svcCtx.Account.PasswordLogin(l.ctx, req.Account, req.Password)
	if err != nil {
		return nil, err
	}
	return loginResponse(result), nil
}
