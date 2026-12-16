// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package handler

import (
	"backend/common/account"
	"net/http"

	"backend/service/redpacket/api/internal/logic"
	"backend/service/redpacket/api/internal/svc"
	"backend/service/redpacket/api/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func getRedPacketDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.RedPacketDetailRequest
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, account.Invalid)
			return
		}

		l := logic.NewGetRedPacketDetailLogic(r.Context(), svcCtx)
		resp, err := l.GetRedPacketDetail(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
