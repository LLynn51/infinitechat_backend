package logic

import (
	"context"

	"backend/service/user/rpc/internal/svc"
	"backend/service/user/rpc/user"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetUserSessionRoleLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetUserSessionRoleLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetUserSessionRoleLogic {
	return &GetUserSessionRoleLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetUserSessionRoleLogic) GetUserSessionRole(in *user.UserSessionRoleReq) (*user.UserSessionRoleResp, error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable()
	}
	if in.UserId <= 0 || in.SessionId <= 0 {
		return nil, rpcError(invalid)
	}
	role, err := l.svcCtx.Social.GroupRole(l.ctx, l.svcCtx.DB, in.UserId, in.SessionId)
	if err != nil {
		return nil, rpcError(err)
	}
	return &user.UserSessionRoleResp{Role: int32(role)}, nil
}
