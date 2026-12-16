FROM golang:1.26.1-bookworm AS build
ARG MINIO_COMMIT=9e49d5e7a648f00e26f2246f4dc28e6b07f8c84a
WORKDIR /src
RUN git init && git remote add origin https://github.com/minio/minio.git && git fetch --depth 1 origin ${MINIO_COMMIT} && git checkout --detach FETCH_HEAD
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -o /out/minio .
COPY health.go /health.go
RUN CGO_ENABLED=0 go build -trimpath -o /out/minio-health /health.go && mkdir /data && chown 10001:10001 /data

FROM scratch
COPY --from=build /out/minio /usr/local/bin/minio
COPY --from=build /out/minio-health /usr/local/bin/minio-health
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /src/LICENSE /licenses/minio/LICENSE
COPY --from=build --chown=10001:10001 /data /data
USER 10001:10001
EXPOSE 9000 9001
ENTRYPOINT ["/usr/local/bin/minio"]
