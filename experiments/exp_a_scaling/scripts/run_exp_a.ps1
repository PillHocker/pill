# Reproducible end-to-end orchestration for Experiment A: Pill Runtime Scaling, Interpolation & Extrapolation.
# Run from the repository root:
#   powershell -ExecutionPolicy Bypass -File experiments/exp_a_scaling/scripts/run_exp_a.ps1
# Use -ForceRefreeze only if intentionally re-running from scratch (destroys prior frozen predictions).
param(
    [switch]$SkipValidate,
    [switch]$ForceRefreeze
)
$ErrorActionPreference = "Stop"

Write-Host "=== Step 1: Validate builds, checksums, and vectorization ==="
if (-not $SkipValidate) {
    wsl.exe python3 experiments/exp_a_scaling/scripts/harness.py --phase validate
    if ($LASTEXITCODE -ne 0) { throw "validate phase failed" }
}

Write-Host "=== Step 2: Measure training set (empty, 1x, 2x, 4x, 8x) ==="
wsl.exe python3 experiments/exp_a_scaling/scripts/harness.py --phase train
if ($LASTEXITCODE -ne 0) { throw "train phase failed" }

Write-Host "=== Step 3: Fit models on {1x,2x,4x,8x} and freeze predictions ==="
$predictArgs = @("experiments/exp_a_scaling/scripts/predict.py")
if ($ForceRefreeze) { $predictArgs += "--force" }
wsl.exe python3 @predictArgs
if ($LASTEXITCODE -ne 0) { throw "predict.py failed" }

Write-Host "=== Step 4: Measure withheld interpolation sizes (1.5x, 3x, 6x) ==="
wsl.exe python3 experiments/exp_a_scaling/scripts/harness.py --phase interp
if ($LASTEXITCODE -ne 0) { throw "interp phase failed" }

Write-Host "=== Step 5: Measure extrapolation sizes (16x, 32x) ==="
wsl.exe python3 experiments/exp_a_scaling/scripts/harness.py --phase extrap
if ($LASTEXITCODE -ne 0) { throw "extrap phase failed" }

Write-Host "=== Step 6: Analyze combined results and verify freeze integrity ==="
wsl.exe python3 experiments/exp_a_scaling/scripts/analyze.py
if ($LASTEXITCODE -ne 0) { throw "analyze.py failed" }

Write-Host "=== Step 7: Render all 7 plots via headless Chrome/Edge ==="
python experiments/exp_a_scaling/scripts/plot.py
if ($LASTEXITCODE -ne 0) { throw "plot.py failed" }

Write-Host "=== Experiment A complete ==="
