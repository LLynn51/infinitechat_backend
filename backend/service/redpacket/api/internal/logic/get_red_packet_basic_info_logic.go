// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package logic

import (
	"backend/common/account"
	"context"

	"backend/service/redpacket/api/internal/svc"
	"backend/service/redpacket/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetRedPacketBasicInfoLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetRedPacketBasicInfoLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetRedPacketBasicInfoLogic {
	return &GetRedPacketBasicInfoLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetRedPacketBasicInfoLogic) GetRedPacketBasicInfo(req *types.RedPacketBasicRequest) (resp *types.RedPacketBasicVO, err error) {
	if l.svcCtx.Packet == nil {
		return nil, account.Unavailable
	}
	actorID, err := actor(l.ctx, "")
	if err != nil {
		return nil, err
	}
	id, err := positive(req.RedPacketId)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.Packet.Basic(l.ctx, actorID, id)
	if err != nil {
		return nil, err
	}
	return convert[types.RedPacketBasicVO](out)
}
