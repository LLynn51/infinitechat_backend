// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package contact

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ModifyFriendApplicationStatusLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewModifyFriendApplicationStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ModifyFriendApplicationStatusLogic {
	return &ModifyFriendApplicationStatusLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ModifyFriendApplicationStatusLogic) ModifyFriendApplicationStatus(req *types.ModifyFriendApplicationStatusReq) (resp *types.FriendDecisionResponse, err error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable
	}
	id, err := self(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	status, err := decisionStatus(req.Status)
	if err != nil {
		return nil, err
	}
	senders, err := senderIDs(req.ReceiveuserIds)
	if err != nil {
		return nil, err
	}
	sessions, err := l.svcCtx.Social.Decide(l.ctx, id, senders, status)
	if err != nil {
		return nil, err
	}
	return decisionVO(sessions), nil
}
