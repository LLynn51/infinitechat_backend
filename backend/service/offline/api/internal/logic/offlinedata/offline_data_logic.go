// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package offlinedata

import (
	"context"

	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type OfflineDataLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewOfflineDataLogic(ctx context.Context, svcCtx *svc.ServiceContext) *OfflineDataLogic {
	return &OfflineDataLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *OfflineDataLogic) OfflineData(req *types.OfflineDataReq) (resp *types.SummaryResponse, err error) {
	if l.svcCtx.Messages == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	items, err := l.svcCtx.Messages.Summaries(l.ctx, id, int(req.PageNum), int(req.PageSize))
	if err != nil {
		return nil, err
	}
	return summaryVO(items), nil
}
