// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type RefreshUriLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewRefreshUriLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RefreshUriLogic {
	return &RefreshUriLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *RefreshUriLogic) RefreshUri(req *types.UserIdRequest) (resp *types.WsUriResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	if _, err := actor(l.ctx, req.UserId); err != nil {
		return nil, err
	}
	return &types.WsUriResponse{WsServerUri: l.svcCtx.Account.Config.WSURL}, nil
}
