$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$tmp = Join-Path $env:TEMP "pill_fair_bench"
New-Item -ItemType Directory -Force $tmp | Out-Null

$pillc = Join-Path $tmp "pillc.exe"
Push-Location (Join-Path $root "bootstrap")
go run . build ..\compiler\main.pill -o $pillc
Pop-Location

function Median-Num([double[]]$vals) {
    $s = $vals | Sort-Object
    return [math]::Round($s[[int]($s.Count / 2)], 2)
}

function Measure-InternalUs([string]$exe, [string[]]$argsList = @(), [int]$runs = 7) {
    $vals = @()
    $chk = ""
    for ($k = 0; $k -lt $runs; $k++) {
        $out = (& $exe @argsList).Trim()
        $parts = $out -split "\s+"
        $vals += [double]$parts[0]
        $chk = $parts[1]
    }
    return [pscustomobject]@{ Us = (Median-Num $vals); Checksum = $chk }
}

function Measure-WallMs([string]$exe, [int]$runs = 7) {
    $vals = @()
    $ec = 0
    for ($k = 0; $k -lt $runs; $k++) {
        $sw = [System.Diagnostics.Stopwatch]::StartNew()
        & $exe
        $sw.Stop()
        $ec = $LASTEXITCODE
        $vals += $sw.Elapsed.TotalMilliseconds
    }
    return [pscustomobject]@{ Ms = (Median-Num $vals); Exit = $ec }
}

Write-Host "=== 1. COUNT BYTES (4 MB buffer, us per 4 MB, internal timer, median of 7) ==="
$cbPill = Join-Path $tmp "cb_pill.exe"
$cbRsDef = Join-Path $tmp "cb_rs_def.exe"
$cbRsNat = Join-Path $tmp "cb_rs_nat.exe"
$cbGo = Join-Path $tmp "cb_go.exe"
Push-Location $root
& $pillc build benchmarks\count_bytes.pill -o $cbPill
rustc -O benchmarks\count_bytes.rs -o $cbRsDef
rustc -C opt-level=3 -C target-cpu=native benchmarks\count_bytes.rs -o $cbRsNat
go build -o $cbGo benchmarks\count_bytes.go
Pop-Location
Write-Host ("  Rust default (-O)      : {0,8:N1} us (chk={1})" -f ($r1=(Measure-InternalUs $cbRsDef)).Us, $r1.Checksum)
Write-Host ("  Rust + AVX2 (native)   : {0,8:N1} us (chk={1})" -f ($r2=(Measure-InternalUs $cbRsNat)).Us, $r2.Checksum)
Write-Host ("  Go (default)           : {0,8:N1} us (chk={1})" -f ($r3=(Measure-InternalUs $cbGo)).Us, $r3.Checksum)
Write-Host ("  Pill (scalar, MIR)     : {0,8:N1} us (chk={1})" -f ($r4=(Measure-InternalUs $cbPill)).Us, $r4.Checksum)

Write-Host ""
Write-Host "=== 2. HASHMAP GROUP & COUNT (2M ops, 16K buckets, total ms, internal timer, median of 7) ==="
$hmPill = Join-Path $tmp "hm_pill.exe"
$hmRsNat = Join-Path $tmp "hm_rs_nat.exe"
$hmGo = Join-Path $tmp "hm_go.exe"
Push-Location $root
& $pillc build benchmarks\hashmap_group.pill -o $hmPill
rustc -C opt-level=3 -C target-cpu=native benchmarks\hashmap_group.rs -o $hmRsNat
go build -o $hmGo benchmarks\hashmap_group.go
Pop-Location
Write-Host ("  Rust std HashMap (Sip) : {0,8:N2} ms (chk={1})" -f (($h1=(Measure-InternalUs $hmRsNat @("std"))).Us/1000.0), $h1.Checksum)
Write-Host ("  Rust OpenMap (splitmix): {0,8:N2} ms (chk={1})" -f (($h2=(Measure-InternalUs $hmRsNat @("open"))).Us/1000.0), $h2.Checksum)
Write-Host ("  Go map[int64]int64     : {0,8:N2} ms (chk={1})" -f (($h3=(Measure-InternalUs $hmGo)).Us/1000.0), $h3.Checksum)
Write-Host ("  Pill std.alloc.hashmap : {0,8:N2} ms (chk={1})" -f (($h4=(Measure-InternalUs $hmPill)).Us/1000.0), $h4.Checksum)

Write-Host ""
Write-Host "=== 3. EXISTING SUITE WITH FAIR RUST FLAGS (wall-clock ms, median of 7) ==="
foreach ($b in @("simd_dot", "http_parse", "arena_graph", "mat_loop")) {
    $pExe = Join-Path $tmp "$b.pill.exe"
    $rDef = Join-Path $tmp "$b.rs_def.exe"
    $rNat = Join-Path $tmp "$b.rs_nat.exe"
    $gExe = Join-Path $tmp "$b.go.exe"
    Push-Location $root
    & $pillc build "benchmarks\$b.pill" -o $pExe
    rustc -O "benchmarks\$b.rs" -o $rDef
    rustc -C opt-level=3 -C target-cpu=native "benchmarks\$b.rs" -o $rNat
    go build -o $gExe "benchmarks\$b.go"
    Pop-Location
    $pm = Measure-WallMs $pExe
    $rd = Measure-WallMs $rDef
    $rn = Measure-WallMs $rNat
    $gm = Measure-WallMs $gExe
    Write-Host "[$b] exit: pill=$($pm.Exit) rsDef=$($rd.Exit) rsNat=$($rn.Exit) go=$($gm.Exit) | bin: pill=$((Get-Item $pExe).Length) B"
    Write-Host ("  Rust default (-O)    : {0,7:N2} ms" -f $rd.Ms)
    Write-Host ("  Rust + AVX2 (native) : {0,7:N2} ms" -f $rn.Ms)
    Write-Host ("  Go                   : {0,7:N2} ms" -f $gm.Ms)
    Write-Host ("  Pill (default MIR)   : {0,7:N2} ms" -f $pm.Ms)
}
