[CmdletBinding()]
param([switch]$CoreOnly)
$ErrorActionPreference = 'Stop'
$localRoot = $PSScriptRoot
$envFile = Join-Path $localRoot '.env'
if (!(Test-Path -LiteralPath $envFile)) {
    $localEnv = Get-Content -Raw -LiteralPath (Join-Path $localRoot '.env.example')
    foreach ($name in @('MYSQL_PASSWORD','MYSQL_ROOT_PASSWORD','REDIS_PASSWORD','MINIO_SECRET_KEY','OTP_SECRET','RPC_SECRET','PROXY_SECRET')) {
        $randomValue = [Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(24)).ToLowerInvariant()
        $localEnv = [regex]::Replace($localEnv, '(?m)^'+$name+'=.*$', $name+'='+$randomValue)
    }
    $localEnv = $localEnv.Replace('MYSQL_PORT=3306','MYSQL_PORT=13306').Replace('REDIS_PORT=6379','REDIS_PORT=16379')
    $localEnv = $localEnv.Replace('ETCD_ENDPOINT=127.0.0.1:2379','ETCD_ENDPOINT=127.0.0.1:12379').Replace('KAFKA_BROKER=127.0.0.1:9092','KAFKA_BROKER=127.0.0.1:19092')
    $localEnv = $localEnv.Replace('MINIO_ENDPOINT=http://127.0.0.1:9000','MINIO_ENDPOINT=http://127.0.0.1:19000').Replace('MINIO_CONSOLE_PORT=9001','MINIO_CONSOLE_PORT=19001')
    $localEnv = $localEnv.Replace('MINIO_ACCESS_KEY=CHANGE_ME_MINIO_ACCESS_KEY','MINIO_ACCESS_KEY=infinitechat-local')
    $localEnv += "`nETCD_PORT=12379`nKAFKA_PORT=19092`nMINIO_PORT=19000`n"
    Set-Content -LiteralPath $envFile -Value $localEnv -Encoding utf8NoBOM
    Write-Host 'Created private .env with random local credentials.'
}
# Upgrade previously generated local environments without replacing credentials.
$existingContent = Get-Content -Raw -LiteralPath $envFile
if ($existingContent -notmatch '(?m)^OTP_SECRET=') {
    $otpSecret = [Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    Add-Content -LiteralPath $envFile -Value "`nOTP_SECRET=$otpSecret`nSMTP_USER=`nSMTP_PASSWORD=`nSMS_URL=`nSMS_KEY=" -Encoding utf8NoBOM
}
if ($existingContent -notmatch '(?m)^RPC_SECRET=') {
    $rpcSecret=[Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    Add-Content -LiteralPath $envFile -Value "`nRPC_SECRET=$rpcSecret" -Encoding utf8NoBOM
}
if ($existingContent -notmatch '(?m)^PROXY_SECRET=') {
    $proxySecret=[Convert]::ToHexString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    Add-Content -LiteralPath $envFile -Value "`nPROXY_SECRET=$proxySecret" -Encoding utf8NoBOM
}
$composeArgs = @('compose','--env-file',$envFile,'-f',(Join-Path $localRoot 'compose.yaml'))
& docker @composeArgs config --quiet
if ($LASTEXITCODE -ne 0) { throw 'Invalid Compose configuration' }
$services = if ($CoreOnly) { @('mysql','redis','mailpit','etcd','minio','kafka') } else { @() }
& docker @composeArgs up -d --wait --wait-timeout 180 @services
if ($LASTEXITCODE -ne 0) { throw 'Dependency startup failed' }
# All expansion happens inside the owned container; no credential is placed in
# host command arguments or printed. This grants only the isolated test schema.
& docker exec infinitechat-mysql sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot -e "CREATE DATABASE IF NOT EXISTS infinitechat_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci; GRANT ALL ON infinitechat_test.* TO ''$MYSQL_USER''@''%'';"'
if ($LASTEXITCODE -ne 0) { throw 'Test schema initialization failed' }
& docker exec infinitechat-mysql sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot -e "CREATE DATABASE IF NOT EXISTS infinitechat_migrations_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci; GRANT ALL ON infinitechat_migrations_test.* TO ''$MYSQL_USER''@''%'';"'
if ($LASTEXITCODE -ne 0) { throw 'Migration test schema initialization failed' }
Write-Host 'Dependencies ready; test schema initialized.'
& docker exec infinitechat-mysql sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot -e "CREATE DATABASE IF NOT EXISTS infinitechat_acceptance_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci; CREATE DATABASE IF NOT EXISTS infinitechat_restore_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci; GRANT ALL ON infinitechat_acceptance_test.* TO ''$MYSQL_USER''@''%''; GRANT ALL ON infinitechat_restore_test.* TO ''$MYSQL_USER''@''%'';"'
if ($LASTEXITCODE -ne 0) { throw 'Acceptance/restore schema initialization failed' }
