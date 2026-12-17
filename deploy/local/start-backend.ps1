$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'import-env.ps1')
$env:GOTOOLCHAIN='local'
$env:RPC_ADDR='127.0.0.1:8105'
$taskRoot=[System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$runtimeDir=Join-Path $taskRoot '.runtime'
$buildDir=Join-Path $runtimeDir ('build-'+[DateTime]::UtcNow.ToString('yyyyMMddHHmmssfff'))
New-Item -ItemType Directory -Path $buildDir -Force | Out-Null
$definitions=@(
    @{name='user-api';package='./service/user/api';config='service/user/api/etc/user-api.yaml';port=8104},
    @{name='user-rpc';package='./service/user/rpc';config='service/user/rpc/etc/user.yaml';port=8105},
    @{name='offline';package='./service/offline/api';config='service/offline/api/etc/offline-api.yaml';port=8101},
    @{name='redpacket';package='./service/redpacket/api';config='service/redpacket/api/etc/redpacket-api.yaml';port=8103},
    @{name='realtime';package='./service/realtime';config='service/realtime/etc/realtime.yaml';port=8102},
    @{name='eventbus';package='./service/eventbus';config='service/eventbus/etc/eventbus.yaml';port=8106},
    @{name='gateway';package='./service/gateway';config='service/gateway/etc/gateway.yaml';port=10010}
)
& (Join-Path $PSScriptRoot 'stop-backend.ps1')
foreach($definition in $definitions){
    $listener=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,$definition.port)
    try {$listener.Start()} catch {throw ('Port '+$definition.port+' is occupied; stop the other backend mode before starting host processes.')} finally {$listener.Stop()}
}
Push-Location (Join-Path $taskRoot 'backend')
try {
    foreach($definition in $definitions){
        $binaryPath=Join-Path $buildDir ($definition.name+'.exe')
        & go build -o $binaryPath $definition.package
        if($LASTEXITCODE -ne 0){throw ('Build failed: '+$definition.name)}
    }
    & go build -o (Join-Path $buildDir 'check-rpc.exe') ./cmd/check-rpc
    if($LASTEXITCODE -ne 0){throw 'RPC probe build failed'}
} finally { Pop-Location }
& (Join-Path $PSScriptRoot 'stop-backend.ps1')
$records=@()
try {
    foreach($definition in $definitions){
        $binaryPath=Join-Path $buildDir ($definition.name+'.exe')
        $configPath=Join-Path (Join-Path $taskRoot 'backend') $definition.config
        $process=Start-Process -FilePath $binaryPath -ArgumentList @('-f',('"{0}"' -f $configPath)) -WorkingDirectory (Join-Path $taskRoot 'backend') -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $runtimeDir ($definition.name+'.stdout.log')) -RedirectStandardError (Join-Path $runtimeDir ($definition.name+'.stderr.log'))
        $records+=@{name=$definition.name;id=$process.Id;path=$binaryPath;port=$definition.port}
        ConvertTo-Json -InputObject @($records) | Set-Content -LiteralPath (Join-Path $runtimeDir 'services.json') -Encoding utf8NoBOM
    }
    foreach($record in $records){
        $ready=$false
        for($attempt=0;$attempt -lt 60;$attempt++){
            $ownedProcess=Get-Process -Id $record.id -ErrorAction SilentlyContinue
            if(!$ownedProcess -or $ownedProcess.Path -ne $record.path){throw ('Process exited before readiness: '+$record.name)}
            if($record.name -eq 'user-rpc'){
                & (Join-Path $buildDir 'check-rpc.exe') 2>$null | Out-Null
                if($LASTEXITCODE -eq 0){$ready=$true;break}
                Start-Sleep -Milliseconds 250
                continue
            }
            try{$health=Invoke-WebRequest ('http://127.0.0.1:'+ $record.port+'/readyz') -TimeoutSec 1;if($health.StatusCode -eq 200){$ready=$true;break}}catch{}
            Start-Sleep -Milliseconds 250
        }
        if(!$ready){throw ('Health check failed: '+$record.name+'; inspect .runtime logs')}
        Write-Host ($record.name+' ready on '+$record.port)
    }
    $gatewayReady=$false
    for($attempt=0;$attempt -lt 60;$attempt++){try{Invoke-WebRequest 'http://127.0.0.1:10010/readyz' -TimeoutSec 1 | Out-Null;$gatewayReady=$true;break}catch{};Start-Sleep -Milliseconds 250}
    if(!$gatewayReady){throw 'Gateway discovery readiness failed'}
    Write-Host 'Gateway: http://127.0.0.1:10010; WebSocket: ws://127.0.0.1:10010/ws/chat'
} catch {
    & (Join-Path $PSScriptRoot 'stop-backend.ps1')
    throw
}
