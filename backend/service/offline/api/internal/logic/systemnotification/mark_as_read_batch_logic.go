// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package systemnotification

import (
	"context"

	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type MarkAsReadBatchLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewMarkAsReadBatchLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MarkAsReadBatchLogic {
	return &MarkAsReadBatchLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *MarkAsReadBatchLogic) MarkAsReadBatch(req *types.MarkNotificationBatchReq) (resp *types.MarkNotificationResponse, err error) {
	if l.svcCtx.Notifications == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	notifications, err := ids(req.NotificationIds)
	if err != nil {
		return nil, err
	}
	changed, err := l.svcCtx.Notifications.Mark(l.ctx, id, notifications)
	if err != nil {
		return nil, err
	}
	return &types.MarkNotificationResponse{Success: true, Changed: changed}, nil
}
