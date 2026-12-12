package logic

import (
	"context"

	"backend/service/user/rpc/internal/svc"
	"backend/service/user/rpc/user"

	"github.com/zeromicro/go-zero/core/logx"
)

type ValidateGroupMessageLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewValidateGroupMessageLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ValidateGroupMessageLogic {
	return &ValidateGroupMessageLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ValidateGroupMessageLogic) ValidateGroupMessage(in *user.ValidateGroupMessageReq) (*user.MessageValidateResp, error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable()
	}
	if in.SenderId <= 0 || in.SessionId <= 0 {
		return nil, rpcError(invalid)
	}
	_, err := l.svcCtx.Social.GroupRole(l.ctx, l.svcCtx.DB, in.SenderId, in.SessionId)
	return validation(err)
}
