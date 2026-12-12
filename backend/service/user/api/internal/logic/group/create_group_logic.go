// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package group

import (
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateGroupLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewCreateGroupLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateGroupLogic {
	return &CreateGroupLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CreateGroupLogic) CreateGroup(req *types.CreateGroupRequest) (resp *types.GroupCreatedVO, err error) {
	if l.svcCtx.Social == nil {
		return nil, unavailable
	}
	id, err := actor(l.ctx, req.CreatorId)
	if err != nil {
		return nil, err
	}
	members, err := ids(req.MemberIds)
	if err != nil {
		return nil, err
	}
	if err := limit(l.ctx, l.svcCtx.Account, id); err != nil {
		return nil, err
	}
	result, err := l.svcCtx.Social.CreateGroup(l.ctx, id, members, req.Name, req.ClientRequestId)
	if err != nil {
		return nil, err
	}
	return createVO(result), nil
}
