// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package systemnotification

import (
	"context"

	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type MarkAllAsReadLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewMarkAllAsReadLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MarkAllAsReadLogic {
	return &MarkAllAsReadLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *MarkAllAsReadLogic) MarkAllAsRead(req *types.NotificationActorReq) (resp *types.MarkNotificationResponse, err error) {
	if l.svcCtx.Notifications == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	changed, err := l.svcCtx.Notifications.MarkAll(l.ctx, id)
	if err != nil {
		return nil, err
	}
	return &types.MarkNotificationResponse{Success: true, Changed: changed}, nil
}
