// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package group

import (
	"backend/common/account"
	"net/http"

	"backend/service/user/api/internal/logic/group"
	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func GetUserGroupsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.GetUserGroupsReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, account.Invalid)
			return
		}

		l := group.NewGetUserGroupsLogic(r.Context(), svcCtx)
		resp, err := l.GetUserGroups(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
