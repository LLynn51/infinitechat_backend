// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package contact

import (
	"backend/common/account"
	"net/http"

	"backend/service/user/api/internal/logic/contact"
	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func ModifyFriendApplicationStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ModifyFriendApplicationStatusReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, account.Invalid)
			return
		}

		l := contact.NewModifyFriendApplicationStatusLogic(r.Context(), svcCtx)
		resp, err := l.ModifyFriendApplicationStatus(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
