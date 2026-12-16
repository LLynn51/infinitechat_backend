// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package logic

import (
	"backend/common/account"
	"context"
	"fmt"
	"time"

	"backend/service/redpacket/api/internal/svc"
	"backend/service/redpacket/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ReceiveRedPacketLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewReceiveRedPacketLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReceiveRedPacketLogic {
	return &ReceiveRedPacketLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ReceiveRedPacketLogic) ReceiveRedPacket(req *types.RedPacketReceiveRequest) (resp *types.ReceiveResultVO, err error) {
	if l.svcCtx.Packet == nil {
		return nil, account.Unavailable
	}
	actorID, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	id, err := positive(req.RedPacketId)
	if err != nil {
		return nil, err
	}
	if err := l.svcCtx.Account.Limit(l.ctx, fmt.Sprintf("packet-claim:%d", actorID), 120, time.Minute); err != nil {
		return nil, err
	}
	out, err := l.svcCtx.Packet.Claim(l.ctx, actorID, id)
	if err != nil {
		return nil, err
	}
	return convert[types.ReceiveResultVO](out)
}
