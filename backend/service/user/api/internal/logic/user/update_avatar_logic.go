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

type UpdateAvatarLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateAvatarLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateAvatarLogic {
	return &UpdateAvatarLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateAvatarLogic) UpdateAvatar(req *types.UpdateAvatarReq) (resp *types.ActionResponse, err error) {
	if l.svcCtx.Media == nil {
		return nil, account.Unavailable
	}
	id, err := actor(l.ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	var upload int64
	if req.UploadId != "" {
		upload, err = account.ParseUserID(req.UploadId)
		if req.Uri != "" {
			fromURL, e := l.svcCtx.Media.IDFromURL(req.Uri)
			if e != nil || fromURL != upload {
				return nil, account.Invalid
			}
		}
	} else {
		upload, err = l.svcCtx.Media.IDFromURL(req.Uri)
	}
	if err != nil {
		return nil, account.Invalid
	}
	if err := l.svcCtx.Media.SetAvatar(l.ctx, id, upload); err != nil {
		return nil, err
	}
	return &types.ActionResponse{Success: true}, nil
}
