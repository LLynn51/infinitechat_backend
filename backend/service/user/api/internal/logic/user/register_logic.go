// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type RegisterLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewRegisterLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RegisterLogic {
	return &RegisterLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *RegisterLogic) Register(req *types.UserRegisterRequest) (resp *types.LoginResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	result, err := l.svcCtx.Account.Register(l.ctx, req.Account, req.Password, req.ConfirmPassword, req.Code, req.Nickname)
	if err != nil {
		return nil, err
	}
	return loginResponse(result), nil
}
