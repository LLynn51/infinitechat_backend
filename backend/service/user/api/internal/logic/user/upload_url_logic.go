// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"backend/common/account"
	"context"
	"fmt"
	"time"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type UploadUrlLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUploadUrlLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UploadUrlLogic {
	return &UploadUrlLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UploadUrlLogic) UploadUrl(req *types.UploadGrantReq) (resp *types.UploadGrantResponse, err error) {
	if l.svcCtx.Media == nil {
		return nil, account.Unavailable
	}
	id, err := actor(l.ctx, "")
	if err != nil {
		return nil, err
	}
	var sid int64
	if req.SessionId != "" {
		sid, err = account.ParseUserID(req.SessionId)
		if err != nil {
			return nil, account.Invalid
		}
	}
	if err := l.svcCtx.Account.Limit(l.ctx, fmt.Sprintf("upload:%d", id), 60, time.Hour); err != nil {
		return nil, err
	}
	r, err := l.svcCtx.Media.Issue(l.ctx, id, req.Purpose, req.Mime, req.FileName, sid, req.Size)
	if err != nil {
		return nil, err
	}
	return &types.UploadGrantResponse{UploadId: r.UploadID, UploadUrl: r.UploadURL, UploadMethod: r.UploadMethod, UploadFields: r.UploadFields, DownloadUrl: r.DownloadURL, ExpiresIn: r.ExpiresIn}, nil
}
