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

type BalanceDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewBalanceDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BalanceDetailLogic {
	return &BalanceDetailLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *BalanceDetailLogic) BalanceDetail(req *types.BalanceDetailReq) (resp *types.BalancePage, err error) {
	if l.svcCtx.Wallet == nil {
		return nil, account.Unavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	r, err := l.svcCtx.Wallet.Entries(l.ctx, id, req.PageNum, req.PageSize)
	if err != nil {
		return nil, err
	}
	out := &types.BalancePage{List: []types.BalanceEntry{}, Total: r.Total, PageNum: r.PageNum, PageSize: r.PageSize, Pages: r.Pages, HasNext: r.HasNext, HasPrevious: r.HasPrevious}
	for _, e := range r.List {
		out.List = append(out.List, types.BalanceEntry{BalanceLogId: e.ID, AmountFen: e.AmountFen, Amount: e.Amount, Type: e.Type, RelatedId: e.RelatedID, CreatedTime: e.CreatedTime})
	}
	return out, nil
}
