[CmdletBinding()]
param([Parameter(Mandatory)][string]$BackupDirectory,[string]$TargetDatabase,[string]$TargetBucket,[switch]$Replace,[switch]$AllowBucketChange)
$ErrorActionPreference='Stop'
if(!$Replace){throw 'Restore replaces the selected database contents; pass -Replace explicitly.'}
. (Join-Path $PSScriptRoot 'import-env.ps1')
$source=[IO.Path]::GetFullPath($BackupDirectory)
$metadata=Get-Content -Raw -LiteralPath (Join-Path $source 'backup.json')|ConvertFrom-Json
if($metadata.version -ne 1){throw 'Unsupported backup version'}
if(!$TargetDatabase){$TargetDatabase=$metadata.database}
if(!$TargetBucket){$TargetBucket=$metadata.bucket}
if($TargetDatabase -notmatch '^[a-zA-Z0-9_]+$'){throw 'Invalid target database name'}
$sqlPath=Join-Path $source 'database.sql'
if((Get-FileHash -LiteralPath $sqlPath -Algorithm SHA256).Hash.ToLowerInvariant() -ne $metadata.databaseSHA256){throw 'Database backup checksum mismatch'}
if((Get-FileHash -LiteralPath (Join-Path $source 'objects/manifest.json') -Algorithm SHA256).Hash.ToLowerInvariant() -ne $metadata.manifestSHA256){throw 'Object manifest checksum mismatch'}
if($TargetBucket -ne $metadata.bucket -and !$AllowBucketChange){throw 'Different target bucket requires -AllowBucketChange'}
$composeArgs=@('compose','--env-file',(Join-Path $PSScriptRoot '.env'),'-f',(Join-Path $PSScriptRoot 'compose.yaml'),'-f',(Join-Path $PSScriptRoot 'compose.container.yaml'))
$activeDatabase=if($env:APP_DATABASE){$env:APP_DATABASE}else{$env:MYSQL_DATABASE}
if($TargetDatabase -eq $activeDatabase){$running=@(& docker @composeArgs ps --services --status running);if($LASTEXITCODE -ne 0){throw 'Cannot verify running services'};if(@($running|Where-Object{$_ -in @('gateway','user-api','user-rpc','offline','redpacket','realtime-a','realtime-b','eventbus')}).Count -gt 0){throw 'Stop application containers before restoring their active database'}}
Get-Content -Raw -LiteralPath $sqlPath | & docker exec -i -e "RESTORE_DATABASE=$TargetDatabase" infinitechat-mysql sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -u"$MYSQL_USER" "$RESTORE_DATABASE"'
if($LASTEXITCODE -ne 0){throw 'Database restore failed'}
$previousDatabase=$env:APP_DATABASE;$previousBucket=$env:APP_MINIO_BUCKET
try {
 $env:APP_DATABASE=$TargetDatabase;$env:APP_MINIO_BUCKET=$TargetBucket
 $importArgs=@('/app/storagectl','-mode','import','-dir','/backup/objects')
 if($AllowBucketChange){$importArgs+='-allow-bucket-change'}
 & docker @composeArgs run --rm -T --no-deps --volume "${source}:/backup:ro" operations @importArgs
 if($LASTEXITCODE -ne 0){throw 'Verified object restore failed'}
 & docker @composeArgs run --rm -T --no-deps operations /app/reconcile
 if($LASTEXITCODE -ne 0){throw 'Restored funds do not reconcile'}
} finally {$env:APP_DATABASE=$previousDatabase;$env:APP_MINIO_BUCKET=$previousBucket}
Write-Host 'Database, published media and financial reconciliation restored successfully.'
