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

type CompleteUploadLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewCompleteUploadLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CompleteUploadLogic {
	return &CompleteUploadLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CompleteUploadLogic) CompleteUpload(req *types.CompleteUploadReq) (resp *types.CompletedUploadResponse, err error) {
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
	r, err := l.svcCtx.Media.Complete(l.ctx, id, upload)
	if err != nil {
		return nil, err
	}
	return &types.CompletedUploadResponse{UploadId: r.UploadID, DownloadUrl: r.DownloadURL, ContentType: r.ContentType, Size: r.Size}, nil
}
