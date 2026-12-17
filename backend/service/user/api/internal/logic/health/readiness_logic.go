// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package health

import (
	"backend/common/account"
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ReadinessLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewReadinessLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadinessLogic {
	return &ReadinessLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ReadinessLogic) Readiness() (resp *types.HealthResponse, err error) {
	if l.svcCtx.Account == nil || l.svcCtx.Account.DB == nil || l.svcCtx.Account.DB.PingContext(l.ctx) != nil {
		return nil, account.Unavailable
	}
	return &types.HealthResponse{Service: "user-api", Status: "ok"}, nil
}
