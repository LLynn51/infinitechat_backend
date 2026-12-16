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

type GetRedPacketDetailLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetRedPacketDetailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetRedPacketDetailLogic {
	return &GetRedPacketDetailLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetRedPacketDetailLogic) GetRedPacketDetail(req *types.RedPacketDetailRequest) (resp *types.RedPacketDetailVO, err error) {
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
	out, err := l.svcCtx.Packet.Detail(l.ctx, actorID, id, req.PageNum, req.PageSize)
	if err != nil {
		return nil, err
	}
	return convert[types.RedPacketDetailVO](out)
}
