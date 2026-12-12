// Package server exposes the generated User RPC implementation with service auth.
package server

import (
	"backend/common/social"
	"backend/service/user/rpc/internal/server"
	"backend/service/user/rpc/internal/svc"
	"backend/service/user/rpc/user"
	"context"
	"crypto/subtle"
	"database/sql"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func Authorize(secret string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		values := metadata.ValueFromIncomingContext(ctx, "authorization")
		if len(secret) < 32 || len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte("Bearer "+secret)) != 1 {
			return nil, status.Error(codes.Unauthenticated, "service authentication required")
		}
		return handler(ctx, req)
	}
}
func Register(grpcServer *grpc.Server, db *sql.DB) {
	ctx := &svc.ServiceContext{DB: db, Social: &social.Service{DB: db}}
	ctx.Config.Name = "user.rpc"
	user.RegisterUserRpcServer(grpcServer, server.NewUserRpcServer(ctx))
}
