$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'import-env.ps1')
$env:GOTOOLCHAIN = 'local'
Push-Location (Join-Path $PSScriptRoot '../../backend')
try {
    & go run ./service/user/api -f service/user/api/etc/user-api.yaml
    if ($LASTEXITCODE -ne 0) { throw 'User API exited with an error' }
} finally { Pop-Location }
