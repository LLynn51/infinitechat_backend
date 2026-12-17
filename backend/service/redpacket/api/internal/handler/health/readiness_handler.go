// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package health

import (
	"net/http"

	"backend/service/redpacket/api/internal/logic/health"
	"backend/service/redpacket/api/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func ReadinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := health.NewReadinessLogic(r.Context(), svcCtx)
		resp, err := l.Readiness()
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
