[CmdletBinding()]
param()
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'import-env.ps1')
$taskRoot=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$backupRoot=Join-Path $taskRoot '.runtime/backups'
$destination=Join-Path $backupRoot ([DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ'))
New-Item -ItemType Directory -Path $destination | Out-Null
$database=if($env:APP_DATABASE){$env:APP_DATABASE}else{$env:MYSQL_DATABASE}
$bucket=if($env:APP_MINIO_BUCKET){$env:APP_MINIO_BUCKET}else{$env:MINIO_BUCKET}
if($database -notmatch '^[a-zA-Z0-9_]+$'){throw 'Invalid backup database name'}
$sqlPath=Join-Path $destination 'database.sql'
& docker exec -e "BACKUP_DATABASE=$database" infinitechat-mysql sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysqldump -u"$MYSQL_USER" --single-transaction --no-tablespaces --set-gtid-purged=OFF --hex-blob "$BACKUP_DATABASE"' | Set-Content -LiteralPath $sqlPath -Encoding utf8NoBOM
if($LASTEXITCODE -ne 0){throw 'Database backup failed'}
$composeArgs=@('compose','--env-file',(Join-Path $PSScriptRoot '.env'),'-f',(Join-Path $PSScriptRoot 'compose.yaml'),'-f',(Join-Path $PSScriptRoot 'compose.container.yaml'))
& docker @composeArgs run --rm -T --no-deps --volume "${destination}:/backup" operations /app/storagectl -mode export -dir /backup/objects
if($LASTEXITCODE -ne 0){throw 'Verified object backup failed'}
$metadata=@{version=1;database=$database;bucket=$bucket;createdAt=[DateTime]::UtcNow.ToString('O');databaseSHA256=(Get-FileHash -LiteralPath $sqlPath -Algorithm SHA256).Hash.ToLowerInvariant();manifestSHA256=(Get-FileHash -LiteralPath (Join-Path $destination 'objects/manifest.json') -Algorithm SHA256).Hash.ToLowerInvariant()}
$metadata|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $destination 'backup.json') -Encoding utf8NoBOM
Write-Output $destination
