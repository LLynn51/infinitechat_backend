# Linux race-runtime verification using the same isolated MySQL schema.
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'import-env.ps1')
$taskRoot=[System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$sourceDir=Join-Path $taskRoot 'backend'
$env:MYSQL_TEST_DSN='{0}:{1}@tcp(mysql:3306)/infinitechat_test?charset=utf8mb4&parseTime=true&loc=UTC' -f $env:MYSQL_USER,$env:MYSQL_PASSWORD
$env:MINIO_TEST_ENDPOINT='http://minio:9000'
$env:KAFKA_TEST_BROKER='kafka:9092'
$env:ETCD_TEST_ENDPOINT='http://etcd:2379'
& docker run --rm --network infinitechat-local --mount "type=bind,source=$sourceDir,target=/workspace,readonly" --mount 'type=volume,source=infinitechat-go-mod-cache,target=/go/pkg/mod' --mount 'type=volume,source=infinitechat-go-build-cache,target=/root/.cache/go-build' --env MYSQL_TEST_DSN --env MINIO_TEST_ENDPOINT --env MINIO_ACCESS_KEY --env MINIO_SECRET_KEY --env KAFKA_TEST_BROKER --env ETCD_TEST_ENDPOINT --env GOTOOLCHAIN=local --workdir /workspace golang:1.26.1-bookworm go test -race -count=1 -timeout=120s ./integration
if($LASTEXITCODE -ne 0){throw 'Linux integration race verification failed'}
