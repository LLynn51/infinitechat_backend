// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package systemnotification

import (
	"context"

	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetUnreadNotificationsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetUnreadNotificationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetUnreadNotificationsLogic {
	return &GetUnreadNotificationsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetUnreadNotificationsLogic) GetUnreadNotifications(req *types.GetUnreadNotificationsReq) (resp *types.NotificationPage, err error) {
	if l.svcCtx.Notifications == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	page, err := l.svcCtx.Notifications.Unread(l.ctx, id, int(req.PageNum), int(req.PageSize))
	if err != nil {
		return nil, err
	}
	return pageVO(page), nil
}
