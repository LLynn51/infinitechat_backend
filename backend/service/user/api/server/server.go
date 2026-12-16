// Package server exposes generated User routes to integration clients.
package server

import (
	"backend/common/account"
	"backend/common/authhttp"
	"backend/common/media"
	"backend/common/social"
	"backend/common/wallet"
	"backend/service/user/api/internal/handler"
	"backend/service/user/api/internal/svc"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/router"
	"net/http"
)

func Handler(c rest.RestConf, accounts *account.Service, socialService *social.Service, mediaServices ...*media.Service) (http.Handler, error) {
	c.DevServer.Enabled = false
	server, err := rest.NewServer(c)
	if err != nil {
		return nil, err
	}
	serviceContext := &svc.ServiceContext{Account: accounts, Social: socialService, Auth: authhttp.Authenticate(accounts)}
	serviceContext.Wallet = &wallet.Service{DB: accounts.DB}
	if len(mediaServices) > 0 {
		serviceContext.Media = mediaServices[0]
	}
	handler.RegisterHandlers(server, serviceContext)
	routes := router.NewRouter()
	for _, route := range server.Routes() {
		if err := routes.Handle(route.Method, route.Path, authhttp.Guard(accounts)(route.Handler)); err != nil {
			return nil, err
		}
	}
	return routes, nil
}
