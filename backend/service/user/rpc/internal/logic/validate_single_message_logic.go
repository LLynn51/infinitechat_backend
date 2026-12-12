package logic

import (
	"context"

	"backend/service/user/rpc/internal/svc"
	"backend/service/user/rpc/user"

	"github.com/zeromicro/go-zero/core/logx"
)

type ValidateSingleMessageLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewValidateSingleMessageLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ValidateSingleMessageLogic {
	return &ValidateSingleMessageLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ValidateSingleMessageLogic) ValidateSingleMessage(in *user.ValidateSingleMessageReq) (*user.MessageValidateResp, error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable()
	}
	if in.SenderId <= 0 || in.ReceiverId <= 0 || in.SessionId <= 0 {
		return nil, rpcError(invalid)
	}
	return validation(l.svcCtx.Social.ValidateDirect(l.ctx, l.svcCtx.DB, in.SenderId, in.ReceiverId, in.SessionId))
}
