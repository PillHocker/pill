# Experiment A: Pill Runtime Scaling, Interpolation & Extrapolation — Technical Report

## Executive Summary

**No, Pill does not maintain an across-the-board runtime speed advantage over GCC C, Clang C, G++, Rust, or Go as input sizes scale from 1× to 32×.** Across the 8 parameterized workloads on Linux x86-64 (WSL2, AMD Ryzen 5 5500GT), Pill's steady-state kernel geometric mean speedup (`Competitor / Pill`, where `> 1.0×` means Pill is faster) is:

| Scale | vs GCC (C) | vs Clang (C) | vs G++ (C++) | vs Rust | vs Go |
|---|---:|---:|---:|---:|---:|
| **1×** | **1.02×** | 0.85× | **1.02×** | 0.89× | **2.20×** |
| **8×** | 0.89× | 0.72× | 0.91× | 0.78× | **1.87×** |
| **32×** | 0.97× | 0.77× | 0.98× | 0.78× | **1.95×** |

Cold-process end-to-end geometric means at `32×` are slightly worse for Pill against every competitor (GCC `0.91×`, Clang `0.74×`, G++ `0.92×`, Rust `0.77×`, Go `1.82×`). The aggregate parity with GCC/G++ (`0.97×–1.02×`) is heavily carried by a single outlier workload (`count_bytes`), where Pill retains a genuine lead (`17.75×` vs GCC at `1×`, falling sharply to `4.03×` vs GCC and `1.96×` vs Rust at `32×` after hitting the L3→DRAM ceiling). On the other 7 workloads at `32×`, Pill leads C/C++/Rust meaningfully only in `arena_graph` (`1.15×–1.36×`, noisy), matches them in `simd_dot` (`1.02×–1.03×`, using explicit AVX2 intrinsics in Pill vs plain loops elsewhere) and `nbody` (`0.97×–1.00×`), and consistently trails C/C++/Rust in `http_parse` (`0.61×–0.77×`), `qsort` (`0.66×–0.79×`), `matmul` (`0.54×–0.66×`), and parameterized `mat_loop` (`0.19×–0.50×`).

**All 72 `(workload × scale)` configurations (432 language×workload×scale cells + `empty`) completed with zero failures, zero timeouts, zero OOMs, and 100% bit-for-bit 64-bit checksum agreement across all 6 compilers.** All 7 freeze-integrity checks passed (`frozen_predictions.json` SHA-256 `a3c49774b73c5817763f6cc3fbaba1c079e7f97f51ac9d5ea2f1a1a3f1b836eb`).

---

## 1. Audit of Existing Benchmark Infrastructure

Inspecting `benchmarks/linux/`, `benchmarks/probes/`, `benchmarks/results/linux.json`, and `compiler/` revealed five methodological issues in the existing suite that affect headline comparisons at `1×`:

1. **Process startup and buffer initialization dominate small `1×` timings.** In `benchmarks/linux/bench.py`, timings include `fork`/`exec`, page faults, and array allocation/initialization. On `count_bytes @ 1×`, Pill's cold setup of the 4 MiB buffer took `4.52 ms` while the 32-pass AVX2 scan itself took only `1.38–1.85 ms` (`74.9%` of cold wall time was non-kernel!). For `empty`, Pill launches in `0.295 ms` vs GCC `0.605 ms`, Rust `0.824 ms`, Go `1.590 ms`.
2. **Backend-specific idiom and auto-vectorization asymmetry.**
   - `count_bytes.pill` matches Pill's MIR loop vectorizer (`pillc mir --explain-vec` confirmed `vec @count_nl bb1: vectorized (VF=32, UF=4, type=32xi8)`) and backend AVX2 byte-count lowering (`128 B/iter` unrolled `vpcmpeqb`/`vpsubb`/`vpsadbw`), yielding ~95 GB/s out of L3 at `1×`.
   - `simd_dot.pill` explicitly invokes hand-written `avx2_*` intrinsics (`avx2_zero`, `avx2_load_i32x8`, `avx2_mul_i32x8`, `avx2_add_i32x8`, `avx2_hsum_i32x8`), while `.c`, `.rs`, and `.go` contain plain scalar loops relying on compiler auto-vectorization (Go does not vectorize it). This asymmetry was preserved as-is per experiment rules and must be read alongside the results.
3. **Compile-time constant sensitivity in `mat_loop`.** In `benchmarks/linux/mat_loop.pill`, loop bounds `200, 256, 256` are compile-time constants (`2.19 ms` wall in original `benchmarks/linux/` vs `2.62 ms` in `linux.json`). Parameterizing `mat_loop` into a standalone function taking runtime bounds and `seed` exposed a severe codegen cliff in Pill:
   - Original hardcoded constants (`200, 256, 256`, no `seed`): `2.190 ms` (wall)
   - Runtime `er`, constant `i < 256, j < 256`, no `seed`: `1.52 ms` (kernel)
   - Runtime `er, ei, ej`, no `seed`: `4.43 ms` (kernel, **2.9× slower**)
   - Runtime `er, ei, ej, seed` (used here across all 6 languages): `8.1 ms` (fast mode) / `12.9 ms` (slow mode) (**5.3×–8.5× slower** than constant `i, j`)
   By contrast, Clang and Rust became *faster* than their `linux.json` baseline under runtime parameters (`1.64 ms` and `1.62 ms` vs `3.07 ms` and `3.30 ms`).
4. **Weak 8-bit checksums.** Original benchmarks exit with `acc % 251`, leaving a `1/251` collision probability. Experiment A replaced this with full 64-bit checksums inside stdout (plus full sortedness checking for `qsort`).
5. **RSS inheritance bug avoided.** Measuring child `ru_maxrss` from Python's `os.posix_spawn` + `os.wait4` reported `26,800 KiB` for *every* language on `empty` due to parent process RSS inheritance. Experiment A isolated execution through a tiny C `fork`/`execv`/`wait4` launcher (`exp_a_runner`), producing exact process RSS (`empty` Pill = `256 KiB`).

---

## 2. Environment & Methodology

| Property | Value |
|---|---|
| OS / Kernel | Linux x86-64 (WSL2), kernel `6.18.33.2-microsoft-standard-WSL2` |
| CPU | `AMD Ryzen 5 5500GT with Radeon Graphics` (3 cores / 6 threads) |
| Cache hierarchy | L1d `96 KiB (3 instances)`, L1i `96 KiB (3 instances)`, L2 `1.5 MiB (3 instances)`, L3 `16 MiB (1 instance)` |
| Memory | `4918.1 MiB` total (`2475.8 MiB` available at start), `2048.0 MiB` swap (`1087.5 MiB` free) |
| Pill | `pillc 0.3.10` stage-3 ELF64 (`build --target linux`, sha256 `2e8223142a3e510a...`) |
| GCC (C) | `gcc 15.2.0` (`-O3 -march=native -ffp-contract=off`) |
| Clang (C) | `Ubuntu clang 21.1.8` (`-O3 -march=native -ffp-contract=off`) |
| G++ (C++) | `g++ 15.2.0` (`-O3 -march=native -ffp-contract=off -std=c++17 -Drestrict=__restrict__ -x c++`) |
| Rust | `rustc 1.101.0` (`-C opt-level=3 -C target-cpu=native`) |
| Go | `go1.26.8 linux/amd64` (`go build`) |
| Seeds | `ORDER_SEED = 20261227` (interleaved execution order), `INPUT_SEED = 0` |
| Phase durations | `train`: `20m7s` · `interp`: `12m1s` · `extrap`: `45m18s` |

### Prediction Freeze Audit

All timestamps are UTC from saved JSON outputs:

| Check | Result |
|---|---|
| `train_utc` | `2026-12-27T05:43:53.069835+00:00` |
| `frozen_utc` | `2026-12-27T05:43:59.377428+00:00` |
| `interp_utc` | `2026-12-27T05:57:33.604488+00:00` |
| `extrap_utc` | `2026-12-27T06:42:57.241637+00:00` |
| `payload_sha256_valid` | `true` |
| `train_sha256_matches` | `true` |
| `interp_saw_same_frozen_sha` | `true` (`a3c49774b73c5817...`) |
| `extrap_saw_same_frozen_sha` | `true` (`a3c49774b73c5817...`) |
| `pillc_sha256_consistent` | `true` (`2e8223142a3e510a...`) |

**Sample-tier adjustment note:** `train` used `slow = 10 cold / 3×5=15 steady` for its single slow config (`arena_graph @ 8×`). Because projecting the original `very_slow` tier to `arena_graph @ 32×` exceeded ~89 minutes total wall time, heavy tiers were tightened *before* running `interp` and `extrap` (`slow = 7 cold / 3×3=9 steady`, `very_slow = 5 cold / 3×2=6 steady`, `ultra_slow = 3 cold / 3×1=3 steady`), while all `fast` and `medium` configs retained full 30-sample steady-state measurements. Exact `n_cold` and `n_steady` appear on every row of `results/*.csv`.

### Baseline (`empty`) and Binary Sizes

| Language | `empty` wall median [95% CI] (ms) | `empty` Peak RSS (KiB) | `empty` binary (B) | `count_bytes` binary (B) |
|---|---:|---:|---:|---:|
| **Pill** | **0.295** [0.289, 0.302] | **256** | **8,279** | **12,426** |
| GCC (C) | 0.605 [0.600, 0.624] | 1,388 | 15,768 | 16,240 |
| Clang (C) | 0.603 [0.594, 0.612] | 1,388 | 15,880 | 16,248 |
| G++ (C++) | 0.608 [0.594, 0.613] | 1,388 | 15,768 | 16,248 |
| Rust | 0.824 [0.812, 0.836] | 2,100 | 4,599,584 | 4,623,616 |
| Go | 1.590 [1.574, 1.624] | 1,396 | 1,821,660 | 2,429,205 |

---

## 3. Runtime Scaling & Relative Speedups (1× to 32×)

![Measured Steady-State Kernel Runtime vs Input Size (1x to 32x)](plots/01_runtime_vs_size.png)

![Normalized Execution Time per Theoretical Work Unit](plots/02_normalized_runtime.png)

![Relative Speedup Curves (Competitor / Pill, Steady-State Kernel)](plots/03_relative_speedup.png)

### Measured Steady-State Kernel Medians (ms)

| Workload | Scale | Pill | GCC | Clang | G++ | Rust | Go |
|---|---:|---:|---:|---:|---:|---:|---:|
| `count_bytes` | 1× | **1.38** | 24.50 | 11.34 | 24.38 | 11.33 | 60.58 |
| `count_bytes` | 1.5× | **6.88** | 44.56 | 28.36 | 45.55 | 25.51 | 145.06 |
| `count_bytes` | 2× | **3.46** | 48.87 | 22.79 | 48.66 | 23.20 | 122.18 |
| `count_bytes` | 3× | **9.06** | 73.72 | 35.55 | 73.61 | 34.90 | 183.77 |
| `count_bytes` | 4× | **19.43** | 98.74 | 47.22 | 99.85 | 49.56 | 243.96 |
| `count_bytes` | 6× | **26.48** | 147.88 | 71.73 | 147.38 | 71.42 | 370.88 |
| `count_bytes` | 8× | **41.09** | 197.39 | 94.82 | 196.35 | 95.78 | 492.65 |
| `count_bytes` | 16× | **88.57** | 391.81 | 190.92 | 391.97 | 190.54 | 984.83 |
| `count_bytes` | 32× | **194.79** | 784.14 | 384.32 | 783.89 | 381.54 | 1971.91 |
| `arena_graph` | 1× | 57.99 | 68.18 | 77.06 | 67.72 | 79.59 | **55.53** |
| `arena_graph` | 4× | 444.99 | 510.81 | 538.53 | 506.88 | 539.76 | **442.13** |
| `arena_graph` | 8× | **1297.49** | 1412.49 | 1507.11 | 1693.30 | 2273.95 | 1386.78 |
| `arena_graph` | 16× | 3558.21 | 3527.54 | 3722.19 | 3599.74 | 3871.41 | **3251.08** |
| `arena_graph` | 32× | **18446.81** | 23421.77 | 21486.00 | 25039.45 | 21138.64 | 18720.14 |
| `mat_loop` | 1× | 12.92 | 4.11 | 1.64 | 4.12 | **1.62** | 14.11 |
| `mat_loop` | 4× | 35.09 | 16.34 | 6.58 | 16.90 | **6.46** | 55.55 |
| `mat_loop` | 8× | 102.17 | 32.29 | 12.88 | 32.34 | **12.72** | 108.80 |
| `mat_loop` | 16× | 202.99 | 64.58 | 25.55 | 64.88 | **25.37** | 217.81 |
| `mat_loop` | 32× | 261.49 | 129.45 | 51.02 | 129.29 | **50.63** | 435.93 |
| `simd_dot` | 1× | 2.00 | 1.94 | 1.93 | 1.94 | **1.91** | 11.52 |
| `simd_dot` | 4× | 8.93 | 8.98 | **8.75** | 9.05 | 8.94 | 47.14 |
| `simd_dot` | 8× | 20.39 | **19.78** | 21.65 | 19.93 | 19.79 | 101.36 |
| `simd_dot` | 16× | **37.16** | 37.98 | 37.67 | 37.88 | 37.91 | 184.45 |
| `simd_dot` | 32× | **74.32** | 76.35 | 76.00 | 76.39 | 76.39 | 367.35 |
| `http_parse` | 1× | 47.87 | 36.59 | 31.96 | 35.87 | **28.76** | 34.72 |
| `http_parse` | 8× | 411.08 | 298.04 | 252.24 | 308.06 | **230.56** | 283.97 |
| `http_parse` | 32× | 1507.38 | 1145.94 | 1002.70 | 1155.91 | **914.35** | 1084.62 |
| `qsort` | 1× | 14.70 | 10.38 | **8.34** | 10.63 | 11.15 | 11.69 |
| `qsort` | 8× | 126.30 | 96.35 | **79.01** | 95.44 | 99.02 | 101.49 |
| `qsort` | 32× | 554.65 | 427.70 | **363.67** | 424.22 | 437.46 | 449.76 |
| `nbody` | 1× | 3.50 | 3.29 | **3.20** | 3.27 | 3.41 | 3.73 |
| `nbody` | 8× | 240.46 | 220.94 | 218.58 | **213.67** | 227.06 | 256.34 |
| `nbody` | 32× | 3377.44 | 3292.73 | 3299.55 | **3292.43** | 3365.75 | 3696.69 |
| `matmul` | 1× | 2.01 | **0.71** | 1.18 | **0.71** | 1.33 | 6.75 |
| `matmul` | 8× | 45.20 | 22.81 | 26.48 | **22.01** | 29.70 | 170.71 |
| `matmul` | 32× | 280.04 | 152.29 | 178.45 | **151.31** | 183.91 | 1086.20 |

*(Full 9-scale data with 95% CIs, IQRs, CVs, and cold timings are in `results/train_1x_8x.csv`, `results/interp_withheld.csv`, `results/extrap_large.csv`, and `results/combined_summary.json`.)*

### Relative Speedup (`Competitor / Pill`) with 95% Bootstrap CIs

| Workload | Scale | vs GCC | vs Clang | vs G++ | vs Rust | vs Go |
|---|---:|---:|---:|---:|---:|---:|
| `count_bytes` | 1× | 17.75× [16.55,18.34] | 8.22× [7.68,8.49] | 17.66× [16.51,18.22] | 8.20× [7.69,8.47] | 43.88× [41.11,45.40] |
| `count_bytes` | 8× | 4.80× [4.15,5.24] | 2.31× [2.00,2.52] | 4.78× [4.14,5.26] | 2.33× [2.01,2.54] | 11.99× [10.38,13.09] |
| `count_bytes` | 32× | 4.03× [3.99,4.14] | 1.97× [1.95,2.03] | 4.02× [4.00,4.14] | 1.96× [1.94,2.01] | 10.12× [10.01,10.39] |
| `arena_graph` | 1× | 1.18× [1.15,1.20] | 1.33× [1.30,1.35] | 1.17× [1.15,1.19] | 1.37× [1.34,1.41] | 0.96× [0.92,0.99] |
| `arena_graph` | 8× | 1.09× [0.81,1.23] | 1.16× [0.90,2.77] | 1.31× [0.83,1.49] | 1.75× [0.99,3.65] | 1.07× [0.77,2.00] |
| `arena_graph` | 32× | 1.27× [0.90,1.57] | 1.16× [0.96,1.77] | 1.36× [0.94,1.49] | 1.15× [0.97,1.71] | 1.01× [0.86,1.45] |
| `mat_loop` | 1× | 0.32× [0.31,0.32] | 0.13× [0.13,0.13] | 0.32× [0.31,0.32] | 0.13× [0.12,0.13] | 1.09× [1.08,1.13] |
| `mat_loop` | 32× | 0.50× [0.32,0.50] | 0.20× [0.13,0.20] | 0.49× [0.32,0.50] | 0.19× [0.12,0.19] | 1.67× [1.07,1.68] |
| `simd_dot` | 1× | 0.97× [0.96,0.99] | 0.97× [0.95,0.98] | 0.97× [0.95,0.99] | 0.96× [0.94,0.97] | 5.77× [5.68,5.83] |
| `simd_dot` | 32× | 1.03× [1.02,1.03] | 1.02× [1.02,1.03] | 1.03× [1.02,1.04] | 1.03× [1.02,1.04] | 4.94× [4.91,4.96] |
| `http_parse` | 1× | 0.76× [0.74,0.78] | 0.67× [0.65,0.73] | 0.75× [0.74,0.76] | 0.60× [0.59,0.62] | 0.73× [0.70,0.75] |
| `http_parse` | 32× | 0.76× [0.75,0.77] | 0.67× [0.66,0.67] | 0.77× [0.76,0.78] | 0.61× [0.60,0.61] | 0.72× [0.71,0.73] |
| `qsort` | 1× | 0.71× [0.66,0.73] | 0.57× [0.53,0.59] | 0.72× [0.68,0.76] | 0.76× [0.71,0.79] | 0.80× [0.74,0.83] |
| `qsort` | 32× | 0.77× [0.76,0.78] | 0.66× [0.64,0.69] | 0.76× [0.75,0.77] | 0.79× [0.78,0.80] | 0.81× [0.80,0.82] |
| `nbody` | 1× | 0.94× [0.93,0.95] | 0.91× [0.91,0.92] | 0.94× [0.93,0.95] | 0.97× [0.96,0.98] | 1.07× [1.06,1.07] |
| `nbody` | 32× | 0.97× [0.94,0.99] | 0.98× [0.94,0.99] | 0.97× [0.95,0.99] | 1.00× [0.96,1.01] | 1.09× [1.06,1.11] |
| `matmul` | 1× | 0.36× [0.31,0.42] | 0.59× [0.49,0.70] | 0.35× [0.31,0.44] | 0.66× [0.58,0.79] | 3.36× [2.93,4.00] |
| `matmul` | 32× | 0.54× [0.54,0.55] | 0.64× [0.63,0.65] | 0.54× [0.53,0.55] | 0.66× [0.65,0.67] | 3.88× [3.86,3.94] |

### Bimodal Timing Observation on `mat_loop` (Pill Only)

Raw steady-state samples for `mat_loop.pill` were strictly bimodal at **~8.1 ms per 1× unit** vs **~12.8 ms per 1× unit** (`1.58×` gap), quantized cleanly in multiples of 6 iterations (one whole steady-state session):

| Scale | Fast sessions (`<10 ms/1×`) | Slow sessions (`≥10 ms/1×`) | Median (`ms/1×`) |
|---|---:|---:|---:|
| `1×` | 6 reps (1 session) | 24 reps (4 sessions) | 12.92 |
| `2×` | 12 reps (2 sessions) | 18 reps (3 sessions) | 12.93 |
| `4×` | 17 reps (~3 sessions) | 13 reps (~2 sessions) | 8.91 |
| `8×` | 6 reps (1 session) | 24 reps (4 sessions) | 12.77 |
| `3×` | 18 reps (3 sessions) | 12 reps (2 sessions) | 8.11 |
| `6×` | 24 reps (4 sessions) | 6 reps (1 session) | 8.17 |
| `16×` | 12 reps (2 sessions) | 18 reps (3 sessions) | 12.70 |
| `32×` | 18 reps (3 sessions) | 12 reps (2 sessions) | 8.19 |

None of GCC, Clang, G++, Rust, or Go exhibited this bimodality (`CV` `1.5%–3.6%` at `8×–32×`). Because hardware performance counters (`perf stat`) are unavailable in the default WSL2 kernel, the exact microarchitectural cause (e.g., per-process vCPU/SMT placement, host P-state/boost, or frontend/DSB alignment interacting with Pill's loop layout) was **not** proven and is reported as an open diagnostic.

---

## 4. Interpolation Accuracy (`1.5×`, `3×`, `6×`)

![Interpolation: Frozen Estimates vs Measured Actual (1.5x, 3x, 6x)](plots/04_interpolation_pred_vs_act.png)

Predictions were fitted strictly on `{1×, 2×, 4×, 8×}` and SHA-256-frozen before running `{1.5×, 3×, 6×}`.

- **Aggregate steady-state kernel (`144` points = 8 workloads × 6 languages × 3 scales):**
  - `selected_model`: median `E = 3.53%`, mean `6.98%`, P90 `17.29%`, max `59.85%`.
  - `theoretical_model`: median `E = 3.76%`, mean `8.92%`, P90 `23.04%`, max `60.46%`.
  - `power_law` (global): median `E = 3.85%`, mean `7.49%`, P90 `18.94%`, max `61.57%`.
- **Aggregate cold wall time:** `selected_model` median `E = 3.98%`, mean `5.58%`, P90 `14.14%`, max `23.49%`.
- **Derived relative speedup (`other / pill`, independent time predictions):** median `E = 4.56%`, P90 `20.17%`, max `106.02%`.

### Interpolation Error by Workload (Absolute ms and Relative `E %` Separately)

| Workload | `selected` med `E` | `selected` max `E` | `selected` med abs (ms) | `selected` max abs (ms) | `theoretical` med `E` | `theoretical` max `E` |
|---|---:|---:|---:|---:|---:|---:|
| `count_bytes` | 2.11% | 59.85% | 1.13 | 53.48 | 2.63% | 60.46% |
| `arena_graph` | 6.02% | 55.12% | 10.86 | 455.33 | 19.83% | 33.32% |
| `mat_loop` | 1.89% | 32.59% | 0.13 | 15.96 | 1.89% | 34.30% |
| `simd_dot` | 4.25% | 8.85% | 0.28 | 5.05 | 6.84% | 14.14% |
| `http_parse` | 3.59% | 6.35% | 3.23 | 18.20 | 3.57% | 4.17% |
| `qsort` | 2.51% | 8.46% | 0.65 | 8.62 | 2.51% | 8.65% |
| `nbody` | 1.33% | 5.58% | 0.32 | 6.70 | 1.39% | 5.58% |
| `matmul` | 12.59% | 23.22% | 0.73 | 16.89 | 14.56% | 23.22% |

**Why `count_bytes @ 1.5×` spiked across ALL 6 languages (`30.7%–59.9%` error):** `count_bytes @ 1.5×` was the very first measurement executed when Phase 3 (`interp`) started, and every language ran slower at `1.5×` than expected from `{1×, 2×, 4×, 8×}` (e.g., Go `145.06 ms` vs `2× = 122.18 ms`, Clang `28.36 ms` vs `2× = 22.79 ms`, Pill `6.88 ms` vs `2× = 3.46 ms`). That points to a transient cold-session/host-boost effect at the start of Phase 3 rather than algorithmic complexity.

---

## 5. Extrapolation Accuracy (`16×`, `32×`)

![Extrapolation: Frozen Predictions vs Measured Actual (16x, 32x)](plots/05_extrapolation_pred_vs_act.png)

![Prediction Error Summary: Interpolation vs Extrapolation](plots/06_prediction_errors.png)

- **Aggregate steady-state kernel (`96` points = 8 workloads × 6 languages × 2 scales):**
  - `selected_model`: median `E = 6.09%`, mean `20.41%`, P90 `49.46%`, max `469.69%`.
  - `theoretical_model`: median `E = 4.71%`, mean `15.05%`, P90 `61.55%`, max `87.92%`.
  - `power_law` (global): median `E = 7.57%`, mean **`14.73%`**, P90 **`39.98%`**, max `160.32%`.
- **Aggregate cold wall time:** `selected_model` median `E = 5.05%`, mean `10.96%`, P90 `24.98%`, max `60.16%`.
- **Derived relative speedup (`other / pill`):** `selected` median `E = 7.76%`, P90 `82.13%`, max `206.79%`; `theoretical` median `E = 4.97%`, P90 `202.81%`, max `236.61%`.

### Extrapolation Error by Model Family (Steady-State Kernel, All 96 Points)

| Model | Interp med `E` | Interp mean `E` | Extrap med `E` | Extrap mean `E` | Extrap P90 `E` | Extrap max `E` |
|---|---:|---:|---:|---:|---:|---:|
| `selected` (per-series CV) | **3.53%** | **6.98%** | 6.09% | 20.41% | 49.46% | 469.69% |
| `theoretical` | 3.76% | 8.92% | **4.71%** | 15.05% | 61.55% | **87.92%** |
| `power_law` | 3.85% | 7.49% | 7.57% | **14.73%** | **39.98%** | 160.32% |
| `linear` (`O(n)`) | 7.51% | 16.45% | 13.15% | 34.58% | 90.93% | 95.64% |
| `nlogn` (`O(n log n)`) | 4.71% | 13.18% | 15.36% | 34.41% | 83.67% | 91.26% |
| `n1_5` (`O(n^1.5)`) | 9.02% | 12.27% | 56.77% | 63.05% | 116.05% | 165.28% |
| `quad` (`O(n²)`) | 10.53% | 13.60% | 116.89% | 161.50% | 336.45% | 469.69% |
| `cubic` (`O(n³)`) | 24.88% | 27.71% | 393.26% | 738.12% | 1543.00% | 2255.31% |

### Extrapolation Error for Pill Specifically (`16×` & `32×`, Steady-State Kernel)

| Workload | Scale | Actual (ms) | `selected` (model) | Pred (ms) | Abs err (ms) | `E` (%) | `theoretical` (model) | Pred (ms) | Abs err (ms) | `E` (%) |
|---|---:|---:|---|---:|---:|---:|---|---:|---:|---:|
| `count_bytes` | 16× | 88.57 | `n1_5` | 96.22 | 7.65 | 8.64% | `linear` | 29.01 | 59.56 | 67.24% |
| `count_bytes` | 32× | 194.79 | `n1_5` | 272.14 | 77.35 | 39.71% | `linear` | 58.03 | 136.76 | 70.21% |
| `arena_graph` | 16× | 3558.21 | `power_law` | 3594.19 | 35.98 | 1.01% | `linear` | 1293.88 | 2264.33 | 63.64% |
| `arena_graph` | 32× | 18446.81 | `power_law` | 9981.21 | 8465.60 | 45.89% | `linear` | 2587.76 | 15859.05 | 85.97% |
| `mat_loop` | 16× | 202.99 | `quad` | 382.20 | 179.21 | 88.28% | `linear` | 160.61 | 42.38 | 20.88% |
| `mat_loop` | 32× | 261.49 | `quad` | 1489.67 | 1228.18 | **469.69%** | `linear` | 318.08 | 56.59 | 21.64% |
| `simd_dot` | 16× | 37.16 | `nlogn` | 41.20 | 4.04 | 10.89% | `linear` | 35.01 | 2.15 | 5.77% |
| `simd_dot` | 32× | 74.32 | `nlogn` | 86.99 | 12.67 | 17.04% | `linear` | 70.03 | 4.29 | 5.78% |
| `http_parse` | 16× | 750.77 | `nlogn` | 859.12 | 108.35 | 14.43% | `linear` | 790.03 | 39.26 | 5.23% |
| `http_parse` | 32× | 1507.38 | `nlogn` | 1788.93 | 281.55 | 18.68% | `linear` | 1580.06 | 72.68 | 4.82% |
| `qsort` | 16× | 263.84 | `nlogn` | 262.71 | 1.13 | 0.43% | `nlogn` | 262.71 | 1.13 | 0.43% |
| `qsort` | 32× | 554.65 | `nlogn` | 546.38 | 8.27 | 1.49% | `nlogn` | 546.38 | 8.27 | 1.49% |
| `nbody` | 16× | 845.47 | `quad` | 900.49 | 55.02 | 6.51% | `quad` | 900.49 | 55.02 | 6.51% |
| `nbody` | 32× | 3377.44 | `quad` | 3601.95 | 224.51 | 6.65% | `quad` | 3601.95 | 224.51 | 6.65% |
| `matmul` | 16× | 97.07 | `n1_5` | 115.27 | 18.20 | 18.75% | `n1_5` | 115.27 | 18.20 | 18.75% |
| `matmul` | 32× | 280.04 | `n1_5` | 325.58 | 45.54 | 16.26% | `n1_5` | 325.58 | 45.54 | 16.26% |

### Major Extrapolation Failure Modes

1. **Automated 4-point model selection overfits noise into superlinear curves:** Only 4 training points (`{1×, 2×, 4×, 8×}`) caused `predict.py` to pick `quad` for `mat_loop` Pill (due to the bimodal `4×` fast / `8×` slow session flip → **+1,228.18 ms / 469.69% error at 32×**), `n1_5` for `simd_dot` Clang (from a tiny `8×` bump `21.65 ms` → **+97.68 ms / 128.53% error at 32×**), and `quad` for `arena_graph` Rust (`8×` spike `2273.95 ms` → **+4,938.08 ms / 127.55% error at 16×**).
2. **Cache-hierarchy regime transitions break every smooth model trained below the boundary:** In `arena_graph`, the working set spans `0.5 MiB` (`1×`) → `4 MiB` (`8×`) → `8 MiB` (`16×`) → `16 MiB` (`32×`, filling L3!). Between `16×` and `32×`, empirical scaling exponents jumped to **2.37–2.80** across all 6 languages (`pill 2.374`, `gcc 2.731`, `clang 2.529`, `cpp 2.798`), causing `theoretical` (`linear`) to underpredict by **86% (`-15,859 ms` for Pill)** and even `power_law` to underpredict by **46%–55% (`-8,466 ms` to `-12,949 ms`)**.
3. **DRAM ceiling breaks `linear` for fast kernels only:** In `count_bytes`, GCC/Clang/G++/Rust/Go scaled almost perfectly linearly (`1×→32×` exponents `1.000–1.016`), so `linear` extrapolated them within `0.2%–1.0%`. Pill, however, jumped from L3-resident (`1.38 ms` at `1×`) to DRAM-bound (`19.43 ms` at `4×`, exponent `1.908` over `1×→4×`, then `1.108` and `1.137` over `8×→32×`), causing `linear` to underpredict Pill by `70.2%` while `n1_5` overpredicted `32×` by `39.7%`.

---

## 6. Peak Memory Usage vs Input Size

![Peak Memory Usage (ru_maxrss) vs Input Size](plots/07_memory_vs_size.png)

Pill consistently achieves the **lowest peak RSS** across every workload and scale because its static zero-libc ELF64 binaries map buffers directly via `mmap` with no libc/allocator arenas or runtime heap:

| Workload | Scale | Buffer (MiB) | Pill (MiB) | GCC/Clang/G++ (MiB) | Rust (MiB) | Go (MiB) |
|---|---:|---:|---:|---:|---:|---:|
| `empty` | 0× | 0.00 | **0.25** | 1.36 | 2.05 | 1.36 |
| `count_bytes` | 1× | 4.00 | **4.00** | 5.73 | 6.17 | 6.27 |
| `count_bytes` | 32× | 128.00 | **128.00** | 129.73 | 130.19 | 130.40 |
| `arena_graph` | 1× | 0.50 | **0.50** | 2.23 | 2.69 | 2.52 |
| `arena_graph` | 32× | 16.00 | **16.00** | 17.73 | 18.19 | 18.27 |
| `simd_dot` | 32× | 4.00 | **4.00** | 5.73 | 6.19 | 6.27 |
| `qsort` | 32× | 244.14 | **244.12** | 245.85 | 246.32 | 246.77 |
| `matmul` | 32× | 12.00 | **12.00** | 13.73 | 14.05 | 14.39 |
| `nbody` | 32× | 0.03 | **0.25** | 1.85 | 2.21 | 2.02 |

At large scales, RSS converges across all 6 languages to `buffer_bytes + fixed_runtime_overhead` (`~0 MiB` Pill, `~1.73 MiB` C/C++, `~2.06–2.21 MiB` Rust, `~2.02–2.63 MiB` Go).

---

## 7. Direct Answers to All 8 Required Questions

1. **Does Pill maintain its speed advantage as input sizes increase?**
   **Partially — only on `count_bytes` (shrinking sharply) and modestly on `arena_graph`; not across the suite.** Overall steady-state geometric mean vs GCC shifts from `1.02×` (`1×`) to `0.89×` (`8×`) and `0.97×` (`32×`), and stays below `1.0×` vs Clang (`0.72×–0.85×`) and Rust (`0.75×–0.89×`) at every scale. On `count_bytes`, Pill stays faster at `32×` (`4.03×` vs GCC, `1.96×` vs Rust, `10.12×` vs Go), but loses roughly **75%** of its `1×` relative margin (`17.75× → 4.03×` vs GCC; `8.20× → 1.96×` vs Rust). On `arena_graph`, Pill remains `1.15×–1.36×` faster than C/C++/Rust at `32×` (wide overlapping CIs due to `ultra_slow` tier `n=3`), and essentially tied with Go (`1.01×`). Against Go overall, Pill maintains a `1.85×–2.20×` geometric mean lead across `1×–32×`.

2. **Which workloads show performance degradation?**
   - **`count_bytes`** suffers the steepest *relative* degradation: Pill's lead drops from `17.75×` (`1×`) to `5.08×` (`4×`) to `4.03×` (`32×`) vs GCC (`8.20× → 1.96×` vs Rust) because Pill's AVX2 byte-count kernel hits the L3→DRAM ceiling at `4×` (`16 MiB`).
   - **`arena_graph`** degrades sharply in *absolute* time per hop for **all 6 languages** (`1×→32×` exponents `1.625–1.706`; `16×→32×` exponents `2.374–2.798`), increasing per-hop latency ~10× from `~5.7 ns/hop` (`1×`) to `~56–76 ns/hop` (`32×`).
   - **`mat_loop` (parameterized)** shows severe codegen sensitivity vs the original hardcoded benchmark (`2.19 ms` → `8.1–12.9 ms`) plus per-session bimodal variance (`1.58×` jump) unique to Pill.
   - **`http_parse`, `qsort`, `matmul`** do *not* degrade further with scale — Pill's disadvantage is roughly constant or slightly narrows with scale (`matmul` vs GCC improves from `0.36×` at `1×` to `0.54×` at `32×`; `qsort` vs Clang improves from `0.57×` to `0.66×`).

3. **Where does Pill outperform or underperform Rust, C, and C++?**
   - **Outperforms C, C++, and Rust:** `count_bytes` across all scales (`1.96×–17.75×`, driven by Pill's backend AVX2 byte-count vectorizer), and `arena_graph` median across most scales (`1.05×–1.75×`, though `16×` vs GCC is `0.99×` and `8×–32×` 95% CIs straddle `1.0×`).
   - **Near parity (±3–6%):** `simd_dot` (`0.95×–1.06×`, though note Pill uses explicit `avx2_*` intrinsics while C/C++/Rust rely on auto-vectorization) and `nbody` at `16×–32×` (`0.97×–1.00×`; slightly slower at `1×–2×` at `0.91×–0.98×`).
   - **Underperforms C, C++, and Rust across all scales:** `http_parse` (`0.56×–0.77×`), `qsort` (`0.56×–0.79×`), `matmul` (`0.35×–0.72×`), and parameterized `mat_loop` (`0.12×–0.50×`).

4. **How accurate is interpolation (`1.5×`, `3×`, `6×`)?**
   Good for well-behaved workloads, noisy across cold-phase starts and bimodal runs. Across all 144 steady-state points, `selected_model` achieved **median `E = 3.53%`**, mean `6.98%`, P90 `17.29%` (max `59.85%` on `count_bytes @ 1.5×` Pill). On `nbody`, `qsort`, `http_parse`, and `simd_dot`, median interpolation error was `1.33%–4.25%`. On cold wall time, max interpolation error dropped to `23.49%` (median `3.98%`).

5. **How accurate is extrapolation (`16×`, `32×`)?**
   Accurate when staying within a single cache/execution regime, and severely wrong when crossing hardware boundaries or overfitting noisy 4-point trends. Across all 96 steady-state points:
   - `selected_model`: median `6.09%`, mean `20.41%`, P90 `49.46%`, max **`469.69%`** (`mat_loop` Pill `32×`, `+1,228.18 ms`).
   - `theoretical_model`: median **`4.71%`**, mean `15.05%`, P90 `61.55%`, max **`87.92%`** (`arena_graph` `32×`).
   - `power_law`: median `7.57%`, mean **`14.73%`**, P90 **`39.98%`**, max `160.32%`.
   For `qsort`, `nbody`, `http_parse`, and C/Rust/Go `count_bytes`, extrapolation errors were `0.2%–6.7%`. For `arena_graph @ 32×`, every model failed badly (`45.9%–86.0%` underprediction for Pill).

6. **Which mathematical model best describes each workload?**
   - `count_bytes`: **`O(n)` (`linear`)** for GCC, Clang, G++, Rust, and Go (`1×→32×` exponents `1.000–1.016`); **piecewise two-regime `O(n)`** for Pill (fast L3 slope below `16 MiB`, DRAM-bound slope above `16 MiB`, overall `1.428` exponent).
   - `arena_graph`: **superlinear piecewise cache/TLB regime** across all 6 languages (`1×→16×` ~`O(n^{1.4–1.5})`, `16×→32×` surging to `O(n^{2.37–2.80})`). No single 2-parameter model trained on `1×–8×` describes it accurately.
   - `mat_loop`: **`O(n)` (`linear`)** across all 5 competitors (`0.990–0.996`); **bimodal `O(n)`** for Pill (`~8.1` vs `~12.8 ms/1×`).
   - `simd_dot`: **`O(n)` (`linear`)** slightly perturbed by L2 (`512 KiB`) crossing (`1×→32×` exponents `0.999–1.064`).
   - `http_parse`: **`O(n)` (`linear`)** across all 6 languages (`0.993–1.002`).
   - `qsort`: **`O(n log n)` (`nlogn`)** across all 6 languages (extrapolation median `E = 2.40%`, max `4.99%` with `selected`!).
   - `nbody`: **`O(n²)` (`quad`)** across all 6 languages (`1×→32×` exponents `1.983–2.002`).
   - `matmul`: **`O(N³) = O(s^{1.5})`** with modest cache-tiling/miss curvature (`1×→32×` exponents `1.423–1.548`).

7. **At what workload sizes does Pill lose its advantage, if applicable?**
   - **`count_bytes`:** Pill does *not* drop below `1.0×` by `32×` (`128 MiB`), remaining `1.96×` faster than Rust and `4.03×` faster than GCC — though its steepest drop occurs at **`4×` (`16 MiB`, L3 capacity)**.
   - **`arena_graph`:** Pill ties or marginally trails Go (`0.91×–0.99×`) at `1×–6×` and `16×`, and ties GCC/G++ within noise at **`16×` (`8 MiB` working set: `0.99×` GCC, `1.01×` G++)** before pulling back ahead in median at `32×` (overlapping CIs).
   - **`simd_dot`:** Pill sits right at parity with C/C++/Rust throughout (`0.95×` at `1.5×`, `1.03×` at `32×`); there is no decisive crossover.
   - **`nbody`:** Pill trails GCC/Clang/G++ at **`1×–2×`** (`0.91×–0.98×`) and at **`8×`** (`0.89×–0.94×`), and converges to near-parity (`0.97×–1.00×`) at `16×–32×`.
   - **`http_parse`, `qsort`, `matmul`, `mat_loop` (vs C/C++/Rust):** Pill never holds a lead at any tested size (`1×` through `32×`).

8. **Are there any memory or CPU bottlenecks?**
   - **Memory bandwidth & L3 capacity (`16 MiB`):** Confirmed bottleneck on `count_bytes` (Pill saturates DRAM bandwidth at `4×` / `16 MiB`, dropping from ~95 GB/s to ~22 GB/s) and `arena_graph` (severe random pointer-chasing latency cliff at `16×–32×`, `8–16 MiB` working set, hitting `~56–76 ns/hop` — likely combined L3 conflict/associativity + dTLB misses, though unverified without hardware perf counters).
   - **Peak RSS is *not* a bottleneck for Pill:** Pill uses strictly less RSS than every competitor at every scale (`1.73–2.63 MiB` lower fixed overhead; exact `0.25 MiB` base vs `1.36–2.05 MiB`).
   - **Compiler/CPU execution bottlenecks in Pill:** (a) scalar/loop codegen trails Clang/Rust on branchy byte scanning (`http_parse`), recursive sorting (`qsort`), dense FP inner loops (`matmul`), and runtime-bounded integer loops (`mat_loop` 5×–8× regression vs hardcoded bounds); (b) Pill's `mat_loop` bimodal `8.1` vs `12.8 ms/1×` session effect requires hardware counter investigation on bare-metal Linux.

---

## 8. Limitations & Open Items

- **No hardware performance counters:** WSL2's default kernel omits `perf stat` PMU access, so L2/L3/dTLB miss rates, branch mispredict rates, IPC, and CPU clock frequency during the `mat_loop` Pill bimodality and `count_bytes @ 1.5×` spike could not be directly observed.
- **Virtualized environment & small sample counts at `16×–32×` heavy scales:** `arena_graph @ 16×, 32×` ran in the `ultra_slow` tier (`3 cold, 3×1=3 steady`), producing wide 95% CIs (`0.90×–1.77×`). Bare-metal Linux with CPU pinning (`taskset`/isolated governor) and larger sample counts would tighten those intervals.
- **One input seed (`INPUT_SEED = 0`):** Multi-seed variation (e.g., random HTTP request sizes, varying newline density in `count_bytes`, skewed pivots in `qsort`) was not tested.
- **No Blood comparison:** Experiment A targeted the 5 requested competitors (`GCC C`, `Clang C`, `G++`, `Rust`, `Go`).
- **Explicit AVX2 asymmetry preserved:** `simd_dot.pill` keeps its manual `avx2_*` intrinsics from `benchmarks/linux/simd_dot.pill`; comparing against manual AVX2 intrinsics in C/C++/Rust was out of scope.
- **Unmodified compiler:** No fixes were attempted for Pill's `mat_loop` runtime-bound/seed regression, `http_parse`, `qsort`, or `matmul` gaps; those are separate compiler engineering follow-ups.
