// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package logic

import (
	"backend/common/account"
	"backend/common/packet"
	"context"
	"fmt"
	"time"

	"backend/service/redpacket/api/internal/svc"
	"backend/service/redpacket/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type SendRedPacketLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewSendRedPacketLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SendRedPacketLogic {
	return &SendRedPacketLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *SendRedPacketLogic) SendRedPacket(req *types.RedPacketSendRequest) (resp *types.RedPacketSendVO, err error) {
	if l.svcCtx.Packet == nil {
		return nil, account.Unavailable
	}
	actorID, err := actor(l.ctx, req.SenderId)
	if err != nil {
		return nil, err
	}
	sid, err := positive(req.SessionId)
	if err != nil {
		return nil, err
	}
	var receiver int64
	if req.ReceiverId != "" {
		receiver, err = positive(req.ReceiverId)
		if err != nil {
			return nil, err
		}
	}
	if req.Type != 0 && req.Type != 3 {
		return nil, account.Invalid
	}
	if err := l.svcCtx.Account.Limit(l.ctx, fmt.Sprintf("packet-send:%d", actorID), 60, time.Hour); err != nil {
		return nil, err
	}
	out, err := l.svcCtx.Packet.Send(l.ctx, actorID, packet.SendRequest{SenderID: actorID, SessionID: sid, SessionType: req.SessionType, ReceiverID: receiver, Kind: req.Body.RedPacketType, TotalAmount: req.Body.TotalAmount, Count: req.Body.TotalCount, Wrapper: req.Body.RedPacketWrapperText, ClientMessageID: req.ClientMessageId})
	if err != nil {
		return nil, err
	}
	return convert[types.RedPacketSendVO](out)
}
