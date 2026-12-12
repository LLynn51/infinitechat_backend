// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type IssueWsTicketLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewIssueWsTicketLogic(ctx context.Context, svcCtx *svc.ServiceContext) *IssueWsTicketLogic {
	return &IssueWsTicketLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *IssueWsTicketLogic) IssueWsTicket() (resp *types.WsTicketResponse, err error) {
	if l.svcCtx.Account == nil {
		return nil, accountUnavailable
	}
	current, err := identity(l.ctx)
	if err != nil {
		return nil, err
	}
	ticket, err := l.svcCtx.Account.IssueTicket(l.ctx, current)
	if err != nil {
		return nil, err
	}
	return &types.WsTicketResponse{Ticket: ticket, ExpiresIn: 30}, nil
}
