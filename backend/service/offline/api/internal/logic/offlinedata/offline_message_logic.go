// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package offlinedata

import (
	"context"

	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type OfflineMessageLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewOfflineMessageLogic(ctx context.Context, svcCtx *svc.ServiceContext) *OfflineMessageLogic {
	return &OfflineMessageLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *OfflineMessageLogic) OfflineMessage(req *types.OfflineMessageReq) (resp *types.MessagePage, err error) {
	if l.svcCtx.Messages == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, "")
	if err != nil {
		return nil, err
	}
	sid, err := sessionID(req.SessionId)
	if err != nil {
		return nil, err
	}
	after, err := cursor(req.AfterSeq, -1)
	if err != nil {
		return nil, err
	}
	page, err := l.svcCtx.Messages.After(l.ctx, id, sid, after, int(req.Limit))
	if err != nil {
		return nil, err
	}
	return pageVO(page), nil
}
