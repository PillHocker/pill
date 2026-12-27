# Experiment A: Pill Runtime Scaling, Interpolation & Extrapolation

Self-contained benchmarking experiment testing whether Pill (`pillc 0.3.10`, native x86-64/AVX2 ELF64 backend) maintains its runtime performance profile against GCC (C), Clang (C), G++ (C++), Rust, and Go as input sizes scale from **1× to 32×**, using strictly frozen interpolation (`1.5×`, `3×`, `6×`) and extrapolation (`16×`, `32×`) predictions trained only on `{1×, 2×, 4×, 8×}`.

No compiler, stdlib, bootstrap, or existing `benchmarks/` files were modified. All compiled artifacts (stage-3 Linux `pillc`, tiny C `wait4` launcher, and all 54 benchmark executables) are created in temporary directories and deleted automatically on exit.

## Directory Layout

- `workloads/` — 9 parameterized benchmarks × 4 source files (`.pill`, `.c` compiled as C11 and C++17, `.rs`, `.go`):
  - `empty`, `count_bytes`, `arena_graph`, `mat_loop`, `simd_dot`, `http_parse`, `qsort`, `nbody`, `matmul`
- `scripts/`
  - `harness.py` — WSL2 builder, 64-bit checksum verifier, C `wait4` launcher, and phase runner (`validate`, `train`, `interp`, `extrap`)
  - `predict.py` — Pure-stdlib weighted regression, LOOCV model selection, and SHA-256-locked prediction freezer
  - `analyze.py` — Freeze integrity verifier, bootstrap ratio CIs, crossover/exponent analyzer, and error aggregator
  - `plot.py` — Pure-stdlib SVG/HTML generator rendered to 2× PNG via headless Chrome/Edge
  - `run_exp_a.ps1` — End-to-end Windows PowerShell orchestration script
- `results/`
  - `environment.json` — CPU/cache/RAM/kernel/compiler versions, flags, seeds, and timeouts (scrubbed of host/user identifiers)
  - `train_1x_8x.{json,csv}` — Measured training set (`empty`, `1×`, `2×`, `4×`, `8×`)
  - `frozen_predictions.{json,csv}` — Predictions fitted strictly on `{1×, 2×, 4×, 8×}` and frozen with SHA-256 + UTC timestamp before running withheld sizes
  - `interp_withheld.{json,csv}` — Measured withheld interpolation sizes (`1.5×`, `3×`, `6×`)
  - `extrap_large.{json,csv}` — Measured extrapolation sizes (`16×`, `32×`)
  - `combined_summary.json` — Merged 9-scale dataset, integrity audit, CIs, crossovers, exponents, and aggregate errors
  - `prediction_errors.csv` — All 3,840 prediction-error rows (signed, absolute ms, relative `%`) across metrics, models, languages, and scales
- `plots/` — 7 generated PNG figures (`01_runtime_vs_size.png` through `07_memory_vs_size.png`)
- `REPORT.md` — Full technical report and honest answers to all 8 research questions

## Reproduction

Run from the repository root on Windows with WSL2 (Ubuntu Linux x86-64 containing `gcc`, `clang`, `g++`, `rustc` on `PATH` or `~/.cargo/bin`, `go`, `python3`) and Chrome or Edge on Windows:

```powershell
# Full end-to-end reproduction (add -ForceRefreeze only to intentionally overwrite frozen predictions)
powershell -ExecutionPolicy Bypass -File experiments/exp_a_scaling/scripts/run_exp_a.ps1
```

Or run each phase manually:

```powershell
wsl.exe python3 experiments/exp_a_scaling/scripts/harness.py --phase validate
wsl.exe python3 experiments/exp_a_scaling/scripts/harness.py --phase train
wsl.exe python3 experiments/exp_a_scaling/scripts/predict.py
wsl.exe python3 experiments/exp_a_scaling/scripts/harness.py --phase interp
wsl.exe python3 experiments/exp_a_scaling/scripts/harness.py --phase extrap
wsl.exe python3 experiments/exp_a_scaling/scripts/analyze.py
python experiments/exp_a_scaling/scripts/plot.py
```

### Guardrails Built Into the Scripts

- `predict.py` refuses to run if any scale outside `{1, 2, 4, 8}` appears in the training input, and refuses to overwrite an existing `frozen_predictions.json` without `--force`.
- `harness.py --phase interp` and `--phase extrap` refuse to run unless `frozen_predictions.json` exists, and record its SHA-256 inside their output JSONs.
- `analyze.py` verifies `payload_sha256`, `train_sha256`, `frozen_predictions_sha256` across phases, chronological UTC ordering (`frozen_utc < interp_utc`, `frozen_utc < extrap_utc`), and consistent stage-3 `pillc_sha256`.

## Workload Scaling Definitions

Every non-empty binary accepts `<scale_num> <scale_den> <warmup_iters> <measure_iters> <seed>` (`seed=0` reproduces baseline constants). All outputs are verified with full 64-bit checksums (plus full sortedness verification for `qsort`).

| Workload | Baseline (`1×`) | Scaling rule (`s = num/den`) | Range (`1×` → `32×`) | Theory | Working set (`1×` → `32×`) |
|---|---|---|---|---|---|
| `empty` | Empty `main()` | N/A (`0×`) | Startup/RSS only | `O(1)` | Base process |
| `count_bytes` | `4 MiB`, 32 passes | `n = (4194304 * num) / den` | `4 MiB` → `128 MiB` | `O(n)` | `4 MiB` → `128 MiB` |
| `arena_graph` | `16,384` nodes, `2,000` starts × `20` × `256` hops | `N` and `starts` scale linearly by `s` | `10.24M` → `327.68M` hops | `O(n)` | `0.5 MiB` → `16 MiB` |
| `mat_loop` | `200 × 256 × 256` int loop | `R = (200 * num) / den` (`I=J=256`) | `13.1M` → `419.4M` iters | `O(n)` | `0` (registers) |
| `simd_dot` | `16,384` `i32`, `2,000` rounds | `n = (16384 * num) / den` | `32.8M` → `1.05B` MACs | `O(n)` | `128 KiB` → `4 MiB` |
| `http_parse` | `500,000` parses of 171-byte req | `iters = (500000 * num) / den` | `0.5M` → `16M` reqs | `O(n)` | `171 B` (L1) |
| `qsort` | `1,000,000` `i64` Hoare quicksort | `N = (1000000 * num) / den` | `1M` → `32M` elems | `O(n log n)` | `7.6 MiB` → `244.1 MiB` |
| `nbody` | `32` bodies, `2,500` steps (`f64`) | `N = (32 * num) / den` | `32` → `1,024` bodies | `O(n²)` | `1 KiB` → `32 KiB` |
| `matmul` | `128×128` `f64`, 4 rounds | `N = round_mult4(isqrt(16384 * s))` | `128` → `724` (`s_eff`: `1×` → `31.99×`) | `O(N³)=O(s^1.5)` | `384 KiB` → `12 MiB` |

## Compilers & Build Flags

Matching `benchmarks/linux/bench.py` (with `-std=c++17` instead of `-fpermissive` for G++):

| Compiler | Version | Flags |
|---|---|---|
| Pill | `pillc 0.3.10` (stage-3 ELF64, sha256 `2e8223142a3e510a...`) | `build --target linux` |
| GCC (C) | `gcc 15.2.0` (`Ubuntu 15.2.0-16ubuntu1`) | `-O3 -march=native -ffp-contract=off` |
| Clang (C) | `Ubuntu clang 21.1.8` | `-O3 -march=native -ffp-contract=off` |
| G++ (C++) | `g++ 15.2.0` (`Ubuntu 15.2.0-16ubuntu1`) | `-O3 -march=native -ffp-contract=off -std=c++17 -Drestrict=__restrict__ -x c++` |
| Rust | `rustc 1.101.0` (`4fe83d837 2026-12-22`) | `-C opt-level=3 -C target-cpu=native` |
| Go | `go1.26.8 linux/amd64` | `build` |

## Measurement & Memory Methodology

- **Cold vs steady-state separation:** Each workload records external `wall_ms` (process launch to exit), internal `setup_ms` (buffer allocation and initial fill), and per-iteration `kernel_ms` (`CLOCK_MONOTONIC` / `SYS_clock_gettime` in Pill, `clock_gettime` in C/C++, `Instant::now` in Rust, `time.Now` in Go). Mutating workloads (`qsort`, `nbody`) re-initialize arrays outside the timed window before every iteration.
- **Exact child peak RSS:** Python's `os.posix_spawn` + `os.wait4` inherited Python's ~26.8 MiB `hiwater_rss` on small binaries. The harness instead executes every run through a tiny compiled C `fork` + `execv` + `wait4` wrapper (`exp_a_runner`, built in the temp directory), yielding exact child RSS (e.g., `empty` Pill = `256 KiB`).
- **Execution order & seeds:** `ORDER_SEED = 20261227`, `INPUT_SEED = 0`. Language execution order is shuffled in every round and every steady-state session.
- **Sample tiers (uniform across all 6 languages per config):**
  - `fast` (`pilot_max <= 0.15s`): 30 cold runs, 5 sessions × 6 steady reps after 2 warmups (30 steady samples).
  - `medium` (`0.15s < pilot_max <= 0.60s`): 15 cold runs, 5 sessions × 6 steady reps after 1 warmup (30 steady samples).
  - `slow` (`0.60s < pilot_max <= 2.50s`): `train` (`arena_graph @ 8×`) used 10 cold / 3×5=15 steady; `interp` and `extrap` used 7 cold / 3×3=9 steady after 1 warmup.
  - `very_slow` (`2.50s < pilot_max <= 5.00s`): 5 cold / 3×2=6 steady after 1 warmup (`nbody @ 32×`).
  - `ultra_slow` (`pilot_max > 5.00s`): 3 cold / 3×1=3 steady after 1 warmup (`arena_graph @ 16×, 32×`).
  - Note: exact `n_cold` and `n_steady` are recorded on every row of the CSV/JSON outputs.
- **Confidence intervals:** Order-statistic 95% CIs on medians; 1,000-resample bootstrap 95% CIs on `Competitor / Pill` speedup ratios.
- **Zero external Python dependencies:** Standard library only (`plot.py` renders SVG/HTML to PNG via headless Chrome/Edge).
