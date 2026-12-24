# Builds pillc three times and requires stage 2 and stage 3 to be identical.
#   .github/scripts/bootstrap.ps1 -Out pillc.exe
param([Parameter(Mandatory = $true)][string]$Out)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$main = Join-Path $root "compiler\main.pill"
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) "pill_bootstrap"
New-Item -ItemType Directory -Force $tmp | Out-Null
$stages = 1..3 | ForEach-Object { Join-Path $tmp "stage$_.exe" }
foreach ($s in $stages) { if (Test-Path $s) { Remove-Item $s } }

Push-Location (Join-Path $root "bootstrap")
try { go run . build $main -o $stages[0] } finally { Pop-Location }
if ($LASTEXITCODE -ne 0) { throw "stage 1 failed" }
& $stages[0] build $main -o $stages[1]
if ($LASTEXITCODE -ne 0) { throw "stage 2 failed" }
& $stages[1] build $main -o $stages[2]
if ($LASTEXITCODE -ne 0) { throw "stage 3 failed" }

$two = (Get-FileHash $stages[1] -Algorithm SHA256).Hash.ToLower()
$three = (Get-FileHash $stages[2] -Algorithm SHA256).Hash.ToLower()
if ($two -ne $three) { throw "stage 2 ($two) and stage 3 ($three) differ" }
Copy-Item $stages[1] $Out -Force
$line = "Stage 2 and stage 3 are identical: $two ($((Get-Item $Out).Length) bytes)"
Write-Host $line
if ($env:GITHUB_STEP_SUMMARY) { Add-Content $env:GITHUB_STEP_SUMMARY $line }
