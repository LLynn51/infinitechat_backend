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

func getRedPacketBasicInfoHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.RedPacketBasicRequest
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, account.Invalid)
			return
		}

		l := logic.NewGetRedPacketBasicInfoLogic(r.Context(), svcCtx)
		resp, err := l.GetRedPacketBasicInfo(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
