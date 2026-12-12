// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package systemnotification

import (
	"backend/common/account"
	"net/http"

	"backend/service/offline/api/internal/logic/systemnotification"
	"backend/service/offline/api/internal/svc"
	"backend/service/offline/api/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func MarkAsReadBatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.MarkNotificationBatchReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, account.Invalid)
			return
		}

		l := systemnotification.NewMarkAsReadBatchLogic(r.Context(), svcCtx)
		resp, err := l.MarkAsReadBatch(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
