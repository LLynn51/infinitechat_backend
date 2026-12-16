// Package server exposes the generated packet routes to integration clients.
package server

import (
	"backend/common/account"
	"backend/common/authhttp"
	"backend/common/packet"
	"backend/service/redpacket/api/internal/handler"
	"backend/service/redpacket/api/internal/svc"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/router"
	"net/http"
)

func Handler(c rest.RestConf, accounts *account.Service, packets *packet.Service) (http.Handler, error) {
	c.DevServer.Enabled = false
	server, err := rest.NewServer(c)
	if err != nil {
		return nil, err
	}
	service := &svc.ServiceContext{Account: accounts, Packet: packets, Auth: authhttp.Authenticate(accounts)}
	handler.RegisterHandlers(server, service)
	routes := router.NewRouter()
	for _, route := range server.Routes() {
		if err := routes.Handle(route.Method, route.Path, authhttp.Guard(accounts)(route.Handler)); err != nil {
			return nil, err
		}
	}
	return routes, nil
}
