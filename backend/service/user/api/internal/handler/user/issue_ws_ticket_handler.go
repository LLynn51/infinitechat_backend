// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"net/http"

	"backend/service/user/api/internal/logic/user"
	"backend/service/user/api/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func IssueWsTicketHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := user.NewIssueWsTicketLogic(r.Context(), svcCtx)
		resp, err := l.IssueWsTicket()
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
