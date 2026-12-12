package logic

import (
	"context"

	"backend/service/user/rpc/internal/svc"
	"backend/service/user/rpc/user"

	"github.com/zeromicro/go-zero/core/logx"
)

type BatchGetUserInfosLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewBatchGetUserInfosLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchGetUserInfosLogic {
	return &BatchGetUserInfosLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *BatchGetUserInfosLogic) BatchGetUserInfos(in *user.BatchGetUserInfosReq) (*user.BatchGetUserInfosResp, error) {
	if l.svcCtx.DB == nil {
		return nil, unavailable()
	}
	items, err := infos(l.ctx, l.svcCtx.DB, in.UserIds)
	if err != nil {
		return nil, err
	}
	return &user.BatchGetUserInfosResp{Users: items}, nil
}
