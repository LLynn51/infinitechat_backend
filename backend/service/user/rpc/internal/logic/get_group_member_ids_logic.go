package logic

import (
	"context"

	"backend/service/user/rpc/internal/svc"
	"backend/service/user/rpc/user"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetGroupMemberIdsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetGroupMemberIdsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetGroupMemberIdsLogic {
	return &GetGroupMemberIdsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetGroupMemberIdsLogic) GetGroupMemberIds(in *user.SessionIdReq) (*user.GroupMemberIdsResp, error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable()
	}
	if in.SessionId <= 0 {
		return nil, rpcError(invalid)
	}
	ids, err := l.svcCtx.Social.GroupMemberIDs(l.ctx, l.svcCtx.DB, in.SessionId)
	if err != nil {
		return nil, rpcError(err)
	}
	return &user.GroupMemberIdsResp{UserIds: ids}, nil
}
