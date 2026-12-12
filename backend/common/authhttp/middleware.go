package authhttp

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"backend/common/account"
	"github.com/zeromicro/go-zero/rest/httpx"
)

type ErrorResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func InstallErrorHandler() {
	httpx.SetErrorHandlerCtx(func(ctx context.Context, err error) (int, any) {
		var problem *account.Error
		if errors.As(err, &problem) {
			return problem.Status, ErrorResponse{problem.Status, problem.Message}
		}
		// Detailed driver/transport failures belong in server logs, never in the
		// response. Request bodies and bearer credentials are not logged here.
		slog.ErrorContext(ctx, "request failed", "error", err)
		return 500, ErrorResponse{500, "服务处理失败，请稍后重试"}
	})
}
func Authenticate(service *account.Service) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if service == nil {
				httpx.ErrorCtx(r.Context(), w, account.Unavailable)
				return
			}
			parts := strings.Fields(r.Header.Get("Authorization"))
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				httpx.ErrorCtx(r.Context(), w, account.Unauthorized)
				return
			}
			identity, err := service.Authenticate(r.Context(), parts[1])
			if err != nil {
				httpx.ErrorCtx(r.Context(), w, err)
				return
			}
			r.Header.Del("X-User-Id")
			r.Header.Del("UserId")
			next(w, r.WithContext(account.WithIdentity(r.Context(), identity)))
		}
	}
}
func Guard(service *account.Service) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			if service != nil && strings.HasPrefix(r.URL.Path, "/api/user/") {
				peer, _, err := net.SplitHostPort(r.RemoteAddr)
				if err != nil {
					peer = r.RemoteAddr
				}
				// Do not accept spoofable X-Forwarded-For values. A deployment using
				// a reverse proxy must enforce its public IP limits at that proxy too.
				if r.URL.Path == "/api/user/sendCaptcha" {
					err = service.Limit(r.Context(), "otp-ip:"+peer, 30, time.Hour)
				} else if r.URL.Path == "/api/user/loginPassword" || r.URL.Path == "/api/user/register" || r.URL.Path == "/api/user/updatePassword" {
					err = service.Limit(r.Context(), "login-ip:"+peer, 60, 15*time.Minute)
				}
				if err != nil {
					httpx.ErrorCtx(r.Context(), w, err)
					return
				}
			}
			next(w, r)
		}
	}
}
