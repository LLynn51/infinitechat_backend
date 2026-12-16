// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package media

import (
	"backend/common/account"
	"net/http"

	"backend/service/user/api/internal/logic/media"
	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func DownloadMediaHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.MediaReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, account.Invalid)
			return
		}

		l := media.NewDownloadMediaLogic(r.Context(), svcCtx)
		err := l.DownloadMedia(&req, w, r)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		}
	}
}
