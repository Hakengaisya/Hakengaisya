param([switch]$Install)
$ErrorActionPreference = "Stop"
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "../..")).Path
Push-Location -LiteralPath $repoRoot
try {
    npm.cmd run company:build
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    if ($Install) {
        & (Join-Path $repoRoot "dist/hakengaisya.exe") install
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }
} finally {
    Pop-Location
}
