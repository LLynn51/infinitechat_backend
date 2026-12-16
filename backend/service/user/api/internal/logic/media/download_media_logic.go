// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package media

import (
	"backend/common/account"
	"context"
	"net/http"
	"strings"

	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type DownloadMediaLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewDownloadMediaLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DownloadMediaLogic {
	return &DownloadMediaLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *DownloadMediaLogic) DownloadMedia(req *types.MediaReq, w http.ResponseWriter, r *http.Request) error {
	if l.svcCtx.Media == nil || l.svcCtx.Account == nil {
		return account.Unavailable
	}
	id, err := account.ParseUserID(req.UploadId)
	if err != nil || id <= 0 {
		return account.Invalid
	}
	var actor int64
	if r.Header.Get("Authorization") != "" {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			return account.Unauthorized
		}
		identity, err := l.svcCtx.Account.Authenticate(r.Context(), parts[1])
		if err != nil {
			return err
		}
		actor = identity.UserID
	}
	return l.svcCtx.Media.Serve(w, r, id, actor)
}
