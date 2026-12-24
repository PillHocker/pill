param(
    [string]$PillcExe = "",
    [switch]$Json   # also write benchmarks\results\windows.json
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$tmp = Join-Path $env:TEMP "pill_bench"
New-Item -ItemType Directory -Force $tmp | Out-Null

if ($PillcExe -eq "") {
    $PillcExe = Join-Path $tmp "pillc.exe"
    Push-Location (Join-Path $root "bootstrap")
    go run . build ..\compiler\main.pill -o $PillcExe
    Pop-Location
}

$benches = @("http_parse", "arena_graph", "mat_loop", "simd_dot")

function Measure-Ms([scriptblock]$action, [int]$runs = 5) {
    $times = @()
    $exitCode = 0
    for ($k = 0; $k -lt $runs; $k++) {
        $sw = [System.Diagnostics.Stopwatch]::StartNew()
        & $action
        $sw.Stop()
        $exitCode = $LASTEXITCODE
        $times += $sw.Elapsed.TotalMilliseconds
    }
    $sorted = $times | Sort-Object
    $median = $sorted[[int]($runs / 2)]
    return [pscustomobject]@{ MedianMs = [math]::Round($median, 2); Exit = $exitCode }
}

Write-Host "=== COMPILE + RUNTIME BENCHMARKS (compile: median of 5, run: median of 15) ==="
$results = [ordered]@{}
foreach ($b in $benches) {
    $pSrc = Join-Path $PSScriptRoot "$b.pill"
    $gSrc = Join-Path $PSScriptRoot "$b.go"
    $rSrc = Join-Path $PSScriptRoot "$b.rs"
    $pExe = Join-Path $tmp "$b.pill.exe"
    $gExe = Join-Path $tmp "$b.go.exe"
    $rExe = Join-Path $tmp "$b.rs.exe"

    $pc = Measure-Ms { & $PillcExe build $pSrc -o $pExe } 5
    $gc = Measure-Ms { go build -o $gExe $gSrc } 5
    $rc = Measure-Ms { rustc -O $rSrc -o $rExe } 5

    $pr = Measure-Ms { & $pExe } 15
    $gr = Measure-Ms { & $gExe } 15
    $rr = Measure-Ms { & $rExe } 15

    $pSz = (Get-Item $pExe).Length
    $gSz = (Get-Item $gExe).Length
    $rSz = (Get-Item $rExe).Length

    Write-Host ""
    Write-Host "[$b] checksums: pill=$($pr.Exit) go=$($gr.Exit) rust=$($rr.Exit)"
    Write-Host ("  Pill : compile={0,7:N2} ms | run={1,7:N2} ms | bin={2,9:N0} B" -f $pc.MedianMs, $pr.MedianMs, $pSz)
    Write-Host ("  Go   : compile={0,7:N2} ms | run={1,7:N2} ms | bin={2,9:N0} B" -f $gc.MedianMs, $gr.MedianMs, $gSz)
    Write-Host ("  Rust : compile={0,7:N2} ms | run={1,7:N2} ms | bin={2,9:N0} B" -f $rc.MedianMs, $rr.MedianMs, $rSz)
    $results[$b] = [ordered]@{
        compile = [ordered]@{ pill = $pc.MedianMs; go = $gc.MedianMs; rust = $rc.MedianMs }
        run     = [ordered]@{ pill = $pr.MedianMs; go = $gr.MedianMs; rust = $rr.MedianMs }
        bytes   = [ordered]@{ pill = $pSz; go = $gSz; rust = $rSz }
    }
}

if ($Json) {
    $dir = Join-Path $PSScriptRoot "results"
    New-Item -ItemType Directory -Force $dir | Out-Null
    $cpu = (Get-CimInstance Win32_Processor).Name.Trim()
    $goVersion = (go version).Split(" ")[2]
    $rustVersion = ((rustc --version).Split(" ")[0..1]) -join " "
    $data = [ordered]@{
        versions = "$cpu - $goVersion - $rustVersion"
        ms       = $results
    }
    $text = ($data | ConvertTo-Json -Depth 5) -replace "`r`n", "`n"
    [System.IO.File]::WriteAllText((Join-Path $dir "windows.json"), "$text`n")
    Write-Host "wrote benchmarks\results\windows.json"
}
