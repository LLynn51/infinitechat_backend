// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package offlinedata

import (
	"context"

	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type MarkSessionReadLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewMarkSessionReadLogic(ctx context.Context, svcCtx *svc.ServiceContext) *MarkSessionReadLogic {
	return &MarkSessionReadLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *MarkSessionReadLogic) MarkSessionRead(req *types.MarkReadReq) (resp *types.ActionResponse, err error) {
	if l.svcCtx.Messages == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, "")
	if err != nil {
		return nil, err
	}
	sid, err := sessionID(req.SessionId)
	if err != nil {
		return nil, err
	}
	seq, err := cursor(req.Seq, -1)
	if err != nil || seq < 0 {
		return nil, invalid
	}
	if err := l.svcCtx.Messages.MarkRead(l.ctx, id, sid, seq); err != nil {
		return nil, err
	}
	return &types.ActionResponse{Success: true}, nil
}
