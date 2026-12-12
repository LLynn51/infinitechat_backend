// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type LogoutLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLogoutLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LogoutLogic {
	return &LogoutLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *LogoutLogic) Logout(req *types.UserIdRequest) (resp *types.ActionResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	if _, err := actor(l.ctx, req.UserId); err != nil {
		return nil, err
	}
	current, err := identity(l.ctx)
	if err != nil {
		return nil, err
	}
	if err := l.svcCtx.Account.Logout(l.ctx, current); err != nil {
		return nil, err
	}
	return &types.ActionResponse{Success: true}, nil
}
