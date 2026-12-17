[CmdletBinding()]
param([switch]$Integration)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'import-env.ps1')
$env:GOTOOLCHAIN = 'local'
$mysqlBuilder = '{0}:{1}@tcp({2}:{3})/{4}?charset=utf8mb4&parseTime=true&loc=UTC'
$env:MYSQL_DSN = $mysqlBuilder -f $env:MYSQL_USER,$env:MYSQL_PASSWORD,$env:MYSQL_HOST,$env:MYSQL_PORT,$env:MYSQL_DATABASE
if ($Integration) {
    $env:MYSQL_TEST_DSN = $mysqlBuilder -f $env:MYSQL_USER,$env:MYSQL_PASSWORD,$env:MYSQL_HOST,$env:MYSQL_PORT,'infinitechat_test'
    $env:MYSQL_MIGRATIONS_TEST_DSN = $mysqlBuilder -f $env:MYSQL_USER,$env:MYSQL_PASSWORD,$env:MYSQL_HOST,$env:MYSQL_PORT,'infinitechat_migrations_test'
    $env:MAILPIT_TEST_URL = 'http://127.0.0.1:18025'
    $env:MINIO_TEST_ENDPOINT = $env:MINIO_ENDPOINT
    $env:KAFKA_TEST_BROKER = $env:KAFKA_BROKER
    $env:ETCD_TEST_ENDPOINT = $env:ETCD_ENDPOINT
} else { Remove-Item Env:MYSQL_TEST_DSN,Env:MYSQL_MIGRATIONS_TEST_DSN,Env:MAILPIT_TEST_URL,Env:MINIO_TEST_ENDPOINT,Env:KAFKA_TEST_BROKER,Env:ETCD_TEST_ENDPOINT -ErrorAction SilentlyContinue }
Push-Location (Join-Path $PSScriptRoot '../../backend')
try {
    & go test -count=1 -timeout=120s ./...
    if ($LASTEXITCODE -ne 0) { throw 'Backend tests failed' }
    if ($Integration) {
        & go run ./cmd/migrate
        if ($LASTEXITCODE -ne 0) { throw 'Application migration failed' }
    }
} finally { Pop-Location }
