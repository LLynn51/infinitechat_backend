// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type LoginCodeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLoginCodeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginCodeLogic {
	return &LoginCodeLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *LoginCodeLogic) LoginCode(req *types.LoginCodeRequest) (resp *types.LoginResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	result, err := l.svcCtx.Account.CodeLogin(l.ctx, req.Account, req.Code)
	if err != nil {
		return nil, err
	}
	return loginResponse(result), nil
}
