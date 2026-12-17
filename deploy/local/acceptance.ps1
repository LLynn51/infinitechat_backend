[CmdletBinding()]
param([switch]$SkipBuild,[switch]$SkipFaults)
$ErrorActionPreference='Stop'
& (Join-Path $PSScriptRoot 'setup.ps1') -CoreOnly
. (Join-Path $PSScriptRoot 'import-env.ps1')
$taskRoot=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$resultRoot=Join-Path $taskRoot '.runtime/acceptance'
New-Item -ItemType Directory -Path $resultRoot -Force | Out-Null
$env:GOTOOLCHAIN='local'
Push-Location (Join-Path $taskRoot 'backend')
try {& go build -o (Join-Path $resultRoot 'acceptance.exe') ./cmd/acceptance;if($LASTEXITCODE -ne 0){throw 'Acceptance client build failed'}} finally {Pop-Location}
$composeArgs=@('compose','--env-file',(Join-Path $PSScriptRoot '.env'),'-f',(Join-Path $PSScriptRoot 'compose.yaml'),'-f',(Join-Path $PSScriptRoot 'compose.container.yaml'))
if(!$SkipBuild){& docker @composeArgs build user-api;if($LASTEXITCODE -ne 0){throw 'Backend container image build failed'}}
$applications=@('gateway','user-api','user-rpc','offline','redpacket','realtime-a','realtime-b','eventbus')
$names=@('APP_DATABASE','APP_MINIO_BUCKET','APP_BUS_TOPIC','INITIAL_BALANCE_FEN','PACKET_TTL_SECONDS')
$previous=@{};foreach($name in $names){$previous[$name]=[Environment]::GetEnvironmentVariable($name,'Process')}
$testTopic='infinitechat-acceptance-'+[DateTime]::UtcNow.ToString('yyyyMMddHHmmssfff')
try {
 & docker @composeArgs stop @applications
 if($LASTEXITCODE -ne 0){throw 'Could not isolate acceptance containers'}
 $env:APP_DATABASE='infinitechat_acceptance_test'
 $env:APP_MINIO_BUCKET='infinitechat-acceptance-test'
 $env:APP_BUS_TOPIC=$testTopic
 $env:INITIAL_BALANCE_FEN='100000'
 $env:PACKET_TTL_SECONDS='5'
 & docker @composeArgs run --rm -T --no-deps operations /app/testcleanup -apply
 if($LASTEXITCODE -ne 0){throw 'Acceptance fixture cleanup failed'}
 & docker @composeArgs up -d --wait --wait-timeout 240
 if($LASTEXITCODE -ne 0){throw 'Acceptance stack did not become healthy'}
 $clientArgs=@('-report',(Join-Path $resultRoot 'report.json'))
 if(!$SkipFaults){$clientArgs+='-faults'}
 & (Join-Path $resultRoot 'acceptance.exe') @clientArgs
 if($LASTEXITCODE -ne 0){throw 'Deployed HTTP/WS acceptance failed'}
 & docker @composeArgs run --rm -T --no-deps operations /app/reconcile
 if($LASTEXITCODE -ne 0){throw 'Acceptance funds do not reconcile'}
 $backupOutput=@(& (Join-Path $PSScriptRoot 'backup.ps1'))
 $backupPath=[string]$backupOutput[-1]
 if(!(Test-Path -LiteralPath (Join-Path $backupPath 'backup.json'))){throw 'Acceptance backup is missing'}
 & (Join-Path $PSScriptRoot 'restore.ps1') -BackupDirectory $backupPath -TargetDatabase infinitechat_restore_test -TargetBucket infinitechat-restore-test -Replace -AllowBucketChange
 if($LASTEXITCODE -ne 0){throw 'Acceptance restore verification failed'}
 @{completed=$true;report=(Join-Path $resultRoot 'report.json');backup=$backupPath;restoredDatabase='infinitechat_restore_test';restoredBucket='infinitechat-restore-test'}|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $resultRoot 'recovery.json') -Encoding utf8NoBOM
} finally {
 # Stop only this Compose project's applications; keep dependency volumes.
 & docker @composeArgs stop @applications
 foreach($name in $names){[Environment]::SetEnvironmentVariable($name,$previous[$name],'Process')}
 & docker @composeArgs up -d --wait --wait-timeout 240
 if($LASTEXITCODE -ne 0){Write-Error 'Normal application stack did not recover after acceptance'}
 & docker exec infinitechat-kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:9092 --delete --if-exists --topic $testTopic | Out-Null
}
Write-Host 'Deployed acceptance and backup/restore passed; normal application stack restored.'
