// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package health

import (
	"backend/common/account"
	"context"

	"backend/service/redpacket/api/internal/svc"
	"backend/service/redpacket/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type HealthLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewHealthLogic(ctx context.Context, svcCtx *svc.ServiceContext) *HealthLogic {
	return &HealthLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *HealthLogic) Health() (resp *types.HealthResponse, err error) {
	if l.svcCtx.Packet == nil || l.svcCtx.Packet.DB == nil {
		return nil, account.Unavailable
	}
	if err := l.svcCtx.Packet.DB.PingContext(l.ctx); err != nil {
		return nil, account.Unavailable
	}
	return &types.HealthResponse{Service: "redpacket-api", Status: "ok"}, nil
}
