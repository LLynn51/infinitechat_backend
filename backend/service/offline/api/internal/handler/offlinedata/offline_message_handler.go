// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package offlinedata

import (
	"backend/common/account"
	"net/http"

	"backend/service/offline/api/internal/logic/offlinedata"
	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func OfflineMessageHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.OfflineMessageReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, account.Invalid)
			return
		}

		l := offlinedata.NewOfflineMessageLogic(r.Context(), svcCtx)
		resp, err := l.OfflineMessage(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
