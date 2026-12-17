param(
    [string]$Path = (Join-Path $PSScriptRoot ".env")
)

if (-not (Test-Path -LiteralPath $Path)) {
    throw "Environment file not found: $Path"
}

$loaded = 0
foreach ($line in Get-Content -LiteralPath $Path) {
    $trimmed = $line.Trim()
    if ($trimmed.Length -eq 0 -or $trimmed.StartsWith("#")) {
        continue
    }

    $parts = $trimmed.Split("=", 2)
    if ($parts.Count -ne 2 -or $parts[0].Trim().Length -eq 0) {
        throw "Invalid environment entry in $Path"
    }

    $name = $parts[0].Trim()
    $value = $parts[1]
    [Environment]::SetEnvironmentVariable($name, $value, "Process")
    $loaded++
}

Write-Host "Loaded $loaded local environment variables from $Path"
