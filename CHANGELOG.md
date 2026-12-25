# Changelog

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [0.3.0] - 2026-12-25

### Added

- General 256-bit AVX2/FMA3 loop vectorizer (`compiler/mir/vectorize.pill`) supporting `32xi8`, `16xi16`, `8xi32`, `4xi64`, `8xf32`, and `4xf64` vector MIR types, 2x–4x unrolling, FMA recognition, reductions (`+`, `&`, `|`, `^`), exact 64-bit wrapping multiply (and `u8`-bounded 32-bit narrowing), runtime pointer-overlap alias checks, scalar tail epilogues, and masked `if`-conversion for byte-predicate counting loops.
- `pillc mir --explain-vec` to print vectorization decisions (VF, UF, element type, runtime alias checks, or skip reason) for every natural loop.
- `@fast_math`, `@inline`, and `@noinline` function attributes (`@fast_math` opts into floating-point reduction reassociation).
- Baseline x86-64 startup CPUID/XGETBV check verifying AVX2 and FMA3 support on both Windows PE32+ and Linux ELF64 executables, exiting cleanly with a stderr diagnostic on older CPUs.
- `--no-pass=<name>` flag on `pillc` (`build`, `run`, `test`, `mir`, `mir-stats`) to disable individual optimization passes (`tail-rec`, `const-fold`, `mem-opt`, `dse`, `dce`, `inline`, `copy-prop`, `cfg`, `hoist-params`, `xmm-promo`, `cond-inc`, `div-strength`, `rotate`, `gvn`, `licm`, `sroa`, `vec`, `all`).
- `pillc mir --loops` to inspect the dominator tree, natural loops, nesting depth, induction variables, and trip counts.
- `popcnt`, `lzcnt`, and `tzcnt` functions in `std.core.math` lowered directly to x86-64 hardware instructions.
- Random-program differential fuzzer in `tools/fuzz/` covering integers, floats (`NaN`, `+/-Inf`, `-0.0`), structs, and pointer arrays (lengths 0..130) with automatic statement shrinking.
- Tail calls compile to loops, including `return x + f(...)`, so deep tail recursion no longer overflows the stack.
- Linux benchmarks against Blood, GCC, Clang and Go (and Rust when installed), plus probe programs, geometric means, and 95% confidence intervals.
- Optimization guide in `docs/optimizations.md`.
- CI runs cross-compiled Linux binaries and compares their answers with GCC's.

### Changed

- Stage 1 scalar optimizer: constant division/remainder via shift-with-sign-fix and magic multiplication (32/64-bit, signed/unsigned), rotate recognition (`rol`/`ror`), `test reg, imm` branch fusion, dominator-based loop analysis (`compiler/mir/loops.pill`), global value numbering (GVN), register-pressure-capped LICM, induction-variable strength reduction, scaled `[base + idx*scale + disp]` addressing, and branchless `cmov` for cheap pure-ALU diamonds.
- Stage 2 float register pipeline: direct XMM linear-scan allocation (`xmm2..xmm15`), Win64 callee-saved XMM preservation across calls, hot `f32`/`f64` alloca promotion into XMM registers, direct `vucomiss`/`vucomisd` float branches, float constant pooling in `.rdata`, and scalar FMA3 (`vfmadd*`) fusion.
- Stage 3 inlining & aggregates: cost-based inlining with call-site constant propagation (IPCP), Scalar Replacement of Aggregates (SROA) with partial-overlap safety, and small-aggregate (<= 16-byte) register-pair ABI.
- Replaced special-case byte-count and additive-self-recursion backend matchers with the general MIR loop vectorizer and tail-recursion optimizer.
- Eliminated quadratic bottlenecks across MIR passes and symbol lookup (`ty_find_fn`/`ty_find_struct` hash tables), cutting self-build time by more than 2x and achieving linear compile-time scaling (~7 ms/kloc on a 50,000-line file).
- Faster codegen: caller-saved register preference for values that do not cross calls, bottom-tested loops, early returns that skip prologue setup, and branchless `if c { n += 1 }` increments.

### Fixed

- Float literals parse to exact round-to-nearest-even IEEE-754 `f64` and `f32` bits, support scientific notation (`1e-9`), and default to `f64` unless constrained by `f32` context.
- IEEE-754 `NaN` equality (`==`) and inequality (`!=`) comparisons on both MIR and `--ast` backends now check the x86 parity flag (`PF`) so `NaN == NaN` is false and `NaN != x` is true.
- SROA partial-overlap handling for `MOP_MEMCOPY`/`MOP_MEMZERO` on tagged enums such as `Result[i64, i32]`.
- Constant folding of unsigned division, remainder, shifts and comparisons.
- `^=`, `|=`, `&=` and `%=` in the older `--ast` backend.
- `examples/basics.pill`, `std.core.io` and `std.alloc.vec` compile again.

## [0.2.0]

- Self-hosted compiler with an SSA intermediate representation, its own x86-64 backend, and Windows and Linux output.
