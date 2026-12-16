// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"backend/common/account"
	"context"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type DownloadUrlLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewDownloadUrlLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DownloadUrlLogic {
	return &DownloadUrlLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *DownloadUrlLogic) DownloadUrl(req *types.DownloadReq) (resp *types.DownloadResponse, err error) {
	if l.svcCtx.Media == nil {
		return nil, account.Unavailable
	}
	id, err := actor(l.ctx, "")
	if err != nil {
		return nil, err
	}
	upload, err := account.ParseUserID(req.UploadId)
	if err != nil {
		return nil, account.Invalid
	}
	uri, err := l.svcCtx.Media.DownloadURL(l.ctx, id, upload)
	if err != nil {
		return nil, err
	}
	return &types.DownloadResponse{DownloadUrl: uri}, nil
}
