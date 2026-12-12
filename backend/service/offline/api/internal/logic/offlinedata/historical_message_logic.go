// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package offlinedata

import (
	"context"

	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type HistoricalMessageLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewHistoricalMessageLogic(ctx context.Context, svcCtx *svc.ServiceContext) *HistoricalMessageLogic {
	return &HistoricalMessageLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *HistoricalMessageLogic) HistoricalMessage(req *types.HistoryMessageReq) (resp *types.MessagePage, err error) {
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
	before, err := cursor(req.BeforeSeq, 0)
	if err != nil {
		return nil, err
	}
	page, err := l.svcCtx.Messages.History(l.ctx, id, sid, before, int(req.Limit))
	if err != nil {
		return nil, err
	}
	return pageVO(page), nil
}
