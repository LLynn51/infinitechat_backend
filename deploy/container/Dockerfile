FROM golang:1.26.1-bookworm AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,id=infinitechat-mod,target=/go/pkg/mod go mod download
COPY backend/ ./
RUN --mount=type=cache,id=infinitechat-mod,target=/go/pkg/mod --mount=type=cache,id=infinitechat-build,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -o /out/user-api ./service/user/api && CGO_ENABLED=0 go build -trimpath -o /out/user-rpc ./service/user/rpc && CGO_ENABLED=0 go build -trimpath -o /out/offline ./service/offline/api && CGO_ENABLED=0 go build -trimpath -o /out/redpacket ./service/redpacket/api && CGO_ENABLED=0 go build -trimpath -o /out/realtime ./service/realtime && CGO_ENABLED=0 go build -trimpath -o /out/eventbus ./service/eventbus && CGO_ENABLED=0 go build -trimpath -o /out/gateway ./service/gateway && CGO_ENABLED=0 go build -trimpath -o /out/migrate ./cmd/migrate && CGO_ENABLED=0 go build -trimpath -o /out/reconcile ./cmd/reconcile && CGO_ENABLED=0 go build -trimpath -o /out/check-rpc ./cmd/check-rpc && CGO_ENABLED=0 go build -trimpath -o /out/healthcheck ./cmd/healthcheck && CGO_ENABLED=0 go build -trimpath -o /out/storagectl ./cmd/storagectl && CGO_ENABLED=0 go build -trimpath -o /out/testcleanup ./cmd/testcleanup

FROM scratch
COPY --from=build /out/ /app/
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY deploy/container/config/ /app/config/
USER 10001:10001
WORKDIR /app
CMD ["/app/gateway","-f","/app/config/gateway.yaml"]
