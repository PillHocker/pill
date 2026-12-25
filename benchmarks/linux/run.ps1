# Pill vs Blood vs GCC vs Clang vs Go (and Rust if installed) on Linux (WSL).
# Builds pillc, cross-compiles the Pill sources, then builds and times everything in WSL.
#   benchmarks\linux\run.ps1               print results
#   benchmarks\linux\run.ps1 -UpdateHtml   also rewrite benchmarks\blood_vs_pill.html and benchmarks\results\linux.json
#   benchmarks\linux\run.ps1 -IncludeHidden also measure wears\hidden_bench (prints aggregate total only)
# WSL needs gcc, clang, go, python3 and blood (on PATH or in ~/.blood/bin); rustc is used if present.
param(
    [string]$PillcExe = "",
    [string]$Distro = "",
    [int]$Runs = 20,
    [switch]$UpdateHtml,
    [switch]$IncludeHidden
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$tmp = Join-Path $env:TEMP "pill_linux_bench"
if (Test-Path $tmp) { Remove-Item -Recurse -Force $tmp }
New-Item -ItemType Directory -Force $tmp | Out-Null

if ($PillcExe -eq "") {
    $PillcExe = Join-Path $tmp "pillc.exe"
    Push-Location (Join-Path $root "bootstrap")
    go run . build ..\compiler\main.pill -o $PillcExe
    $code = $LASTEXITCODE
    Pop-Location
    if ($code -ne 0) { throw "building pillc failed" }
}

foreach ($src in Get-ChildItem (Join-Path $PSScriptRoot "*.pill")) {
    & $PillcExe build --target linux $src.FullName -o (Join-Path $tmp "$($src.BaseName).pill.elf")
    if ($LASTEXITCODE -ne 0) { throw "pillc failed on $($src.Name)" }
}

$probes = Join-Path $root "benchmarks\probes"
New-Item -ItemType Directory -Force (Join-Path $tmp "probes") | Out-Null
foreach ($src in Get-ChildItem (Join-Path $probes "*.pill")) {
    & $PillcExe build --target linux $src.FullName -o (Join-Path $tmp "probes\$($src.BaseName).pill.elf")
    if ($LASTEXITCODE -ne 0) { throw "pillc failed on $($src.Name)" }
}

$hidden = Join-Path $root "wears\hidden_bench"
$useHidden = $IncludeHidden -and (Test-Path $hidden)
if ($useHidden) {
    New-Item -ItemType Directory -Force (Join-Path $tmp "hidden") | Out-Null
    foreach ($src in Get-ChildItem (Join-Path $hidden "*.pill")) {
        & $PillcExe build --target linux $src.FullName -o (Join-Path $tmp "hidden\$($src.BaseName).pill.elf")
        if ($LASTEXITCODE -ne 0) { throw "pillc failed on hidden $($src.Name)" }
    }
}

$wsl = @()
if ($Distro -ne "") { $wsl += @("-d", $Distro) }
function ConvertTo-WslPath([string]$path) {
    $out = & wsl @wsl wslpath -a ($path -replace '\\', '/')
    if ($LASTEXITCODE -ne 0) { throw "WSL is not responding" }
    return "$out".Trim()
}
$benchArgs = @("--pill-dir", (ConvertTo-WslPath $tmp), "--runs", $Runs, "--probe-src", (ConvertTo-WslPath $probes))
if ($useHidden) {
    $benchArgs += @("--hidden-src", (ConvertTo-WslPath $hidden))
}
if ($UpdateHtml) {
    $results = Join-Path $root "benchmarks\results"
    New-Item -ItemType Directory -Force $results | Out-Null
    $benchArgs += @("--html", (ConvertTo-WslPath (Join-Path $root "benchmarks\blood_vs_pill.html")))
    $benchArgs += @("--json", "$(ConvertTo-WslPath $results)/linux.json")
}
& wsl @wsl python3 (ConvertTo-WslPath (Join-Path $PSScriptRoot "bench.py")) @benchArgs
if ($LASTEXITCODE -ne 0) { throw "bench.py failed" }
