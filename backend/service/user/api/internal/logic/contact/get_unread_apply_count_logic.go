// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package contact

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetUnreadApplyCountLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetUnreadApplyCountLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetUnreadApplyCountLogic {
	return &GetUnreadApplyCountLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetUnreadApplyCountLogic) GetUnreadApplyCount(req *types.ContactActorReq) (resp *types.CountResponse, err error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable
	}
	id, err := self(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	count, err := l.svcCtx.Social.UnreadApplications(l.ctx, id)
	if err != nil {
		return nil, err
	}
	return &types.CountResponse{Count: count}, nil
}
