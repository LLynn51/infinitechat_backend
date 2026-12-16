// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"backend/common/account"
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type BalanceLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewBalanceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BalanceLogic {
	return &BalanceLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *BalanceLogic) Balance(req *types.BalanceReq) (resp *types.BalanceResponse, err error) {
	if l.svcCtx.Wallet == nil {
		return nil, account.Unavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	r, err := l.svcCtx.Wallet.Balance(l.ctx, id)
	if err != nil {
		return nil, err
	}
	return &types.BalanceResponse{BalanceFen: r.BalanceFen, Balance: r.Balance}, nil
}
