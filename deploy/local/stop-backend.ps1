$ErrorActionPreference='Stop'
$taskRoot=[System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$runtimeDir=Join-Path $taskRoot '.runtime'
$prefix=$runtimeDir+[System.IO.Path]::DirectorySeparatorChar
foreach($registryName in @('services.json','user-api.process.json')) {
    $registryPath=Join-Path $runtimeDir $registryName
    if(!(Test-Path -LiteralPath $registryPath)){continue}
    $records=Get-Content -Raw -LiteralPath $registryPath | ConvertFrom-Json
    foreach($record in @($records)) {
        $binaryPath=[System.IO.Path]::GetFullPath($record.path)
        if(!$binaryPath.StartsWith($prefix,[System.StringComparison]::OrdinalIgnoreCase)){throw 'Process registry points outside the task runtime directory'}
        $ownedProcess=Get-Process -Id ([int]$record.id) -ErrorAction SilentlyContinue
        if(!$ownedProcess){continue}
        if($ownedProcess.Path -ne $binaryPath){Write-Host 'Skipped a reused PID belonging to another executable.';continue}
        Stop-Process -Id $ownedProcess.Id -Force
        $ownedProcess.WaitForExit(10000) | Out-Null
    }
    Remove-Item -LiteralPath $registryPath
}
Write-Host 'Stopped recorded backend development processes.'
