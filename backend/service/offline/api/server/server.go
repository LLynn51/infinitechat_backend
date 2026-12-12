// Package server exposes production route registration for integration tests.
package server

import (
	"backend/common/account"
	"backend/common/authhttp"
	"backend/common/messaging"
	"backend/common/notifications"
	"backend/service/offline/api/internal/handler"
	"backend/service/offline/api/internal/svc"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/router"
	"net/http"
)

func Register(server *rest.Server, accounts *account.Service, messages *messaging.Service) {
	ctx := &svc.ServiceContext{Account: accounts, Messages: messages, Notifications: &notifications.Service{DB: messages.DB}, Auth: authhttp.Authenticate(accounts)}
	handler.RegisterHandlers(server, ctx)
}
func Handler(c rest.RestConf, accounts *account.Service, messages *messaging.Service) (http.Handler, error) {
	c.DevServer.Enabled = false
	server, err := rest.NewServer(c)
	if err != nil {
		return nil, err
	}
	Register(server, accounts, messages)
	routes := router.NewRouter()
	for _, route := range server.Routes() {
		if err := routes.Handle(route.Method, route.Path, authhttp.Guard(accounts)(route.Handler)); err != nil {
			return nil, err
		}
	}
	return routes, nil
}
