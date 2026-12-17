[CmdletBinding()]
param([switch]$SkipBuild)
$ErrorActionPreference='Stop'
& (Join-Path $PSScriptRoot 'setup.ps1') -CoreOnly
if($LASTEXITCODE -ne 0){throw 'Dependency setup failed'}
$composeArgs=@('compose','--env-file',(Join-Path $PSScriptRoot '.env'),'-f',(Join-Path $PSScriptRoot 'compose.yaml'),'-f',(Join-Path $PSScriptRoot 'compose.container.yaml'))
& docker @composeArgs config --quiet
if($LASTEXITCODE -ne 0){throw 'Container configuration is invalid'}
if(!$SkipBuild){& docker @composeArgs build user-api;if($LASTEXITCODE -ne 0){throw 'Backend image build failed'}}
& (Join-Path $PSScriptRoot 'stop-backend.ps1')
& docker @composeArgs up -d --wait --wait-timeout 240
if($LASTEXITCODE -ne 0){throw 'Container stack failed health checks'}
Write-Host 'Container backend ready: http://127.0.0.1:10010'
