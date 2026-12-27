# Changelog

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [0.3.10] - 2026-12-26 (beta)

### Added

- Signature keywords `ply` (lexical algebraic effect handlers as statements and expressions, multi-effect clauses, frameless leaf handlers, entry-block vtable hoisting, and lexical direct-call devirtualization), `plow` (non-aliasing data-parallel loops vectorized without runtime alias checks), and `pea` (`pea fn` and inline `pea { ... }` blocks with transitive static `/ no_alloc` enforcement).
- Native Linux 3-stage self-hosting bootstrap directly from Go (`bootstrap/elf.go`, `.github/scripts/bootstrap.sh`, and `linux-selfhost` GitHub Actions CI job) with zero Windows dependency.
- Full-featured ARM64 backend (`compiler/backend/arm64.pill`, `compiler/backend/mir_arm64.pill`): `f64`/`f32` FP arithmetic/comparisons/casts, `MOP_MEMCOPY`/`MOP_MEMZERO` + 2-register struct returns, `ply` indirect `BLR` effect calls, inline `.rdata` strings, Linux & macOS ARM64 syscall trampolines, `x19`–`x28` local promotion, `x12`–`x15` temp register allocation, and 2×128-bit AArch64 NEON SIMD lowering (`PASS_VEC` enabled for ARM64), verified live on `qemu-aarch64`.
- Real TCP + HTTP/1.1 servers on both Linux (`compiler/backend/elf.pill` socket syscalls + `stdlib/net/tcp_linux.pill` + `examples/http_server_linux.pill`) and Windows (`ws2_32.dll` Winsock2 in `stdlib/net/tcp.pill` + `examples/http_server_win.pill`), verified live over loopback TCP.
- Zero-allocation stdlib modules: `stdlib/math/vec.pill`, `stdlib/ds/ringbuf.pill`, `stdlib/ml/kernels.pill`, `stdlib/crypto/chacha20.pill`, and `examples/ply_devirt.pill`.
- General x86-64 backend optimizations (`compiler/backend/x64.pill`, `compiler/backend/mir_x64.pill`): in-place `cb_cast_reg`, fused `add+gep+store` and direct-`RAX` byte-array stores, unlocked dead incoming-parameter volatile GPRs for linear-scan temps, and `val_zext_sz` redundant cast elision.

### Removed

- Pruned early non-production prototype modules (`hot_patch.pill`, `trace_matrix.pill`, `stdlib/cluster/*`, `stdlib/gpu/device.pill`) to keep the codebase strictly auditable and production-real.

## [0.3.4] - 2026-12-26 (beta)

### Added

- Compiler-native reverse-mode automatic differentiation on SSA MIR (`compiler/mir/autodiff.pill`, `@grad` attribute synthesizing `grad_<fn>`) and `/ no_alloc` forward-mode `Dual64` autodiff in `stdlib/ml/autodiff.pill`.
- Zero-copy distributed wire framing & typed RPC effects (`stdlib/cluster/wire.pill`, `stdlib/cluster/rpc.pill`) with FNV-1a checksum verification and `/ no_alloc` decoding.
- Live hot-reload function manifest emitter (`compiler/backend/hot_patch.pill`, `pillc build --hot` writing `.hot.json` with per-function SHA-256 fingerprints).
- Safety-critical `pill-safe` subset checker & source-to-MIR traceability matrix emitter (`compiler/cert/trace_matrix.pill`, `--cert`) plus `spec/qualification_kit.md`.

## [0.3.3] - 2026-12-26 (beta)

### Added

- Pure-Pill WebAssembly 1.0 binary backend (`compiler/backend/wasm32.pill`, `--target=wasm32`) emitting compact `< 8 KB` `.wasm` modules directly from SSA MIR, verified end-to-end in V8/Node.js (including recursive functions and loops).
- GPU compute `@kernel` attribute (`compiler/frontend/parser.pill`) with pure-Pill SPIR-V 1.5 binary emitter (`compiler/backend/spirv.pill`, `--target=spirv`) and NVIDIA PTX 8.0 ISA emitter (`compiler/backend/ptx.pill`, `--target=ptx`).
- Zero-allocation stdlib cryptography (`stdlib/crypto/sha256.pill`, verified against NIST FIPS 180-4 vectors) and strided tensor views (`stdlib/gpu/tensor.pill`, zero-copy transpose and matmul).
- Draft memory and concurrency model specification in `spec/memory_model.md`.

## [0.3.2] - 2026-12-26 (beta)

### Added

- Multi-architecture ARM64 (AArch64) machine-code encoder (`compiler/backend/arm64.pill`), AAPCS64 MIR backend (`compiler/backend/mir_arm64.pill`), Linux ARM64 ELF64 (`--target=arm64-linux`), and signed macOS ARM64 Mach-O 64-bit emitter (`compiler/backend/macho.pill`, `--target=arm64-macos`) with pure-Pill SHA-256 `LC_CODE_SIGNATURE` 4 KB page hashes.
- Native DWARF v4 `.debug_line` and `.symtab` emitter (`compiler/backend/dwarf.pill`, `-g` / `--debug` on Linux ELF64) verified with `readelf --debug-dump=decodedline` and `readelf -s`.
- Built-in C99 header importer (`compiler/interop/c_import.pill`): `import c "header.h" [from "lib.dll"]` translating C structs, typedefs, enums, and function prototypes directly into Pill bindings.
- Integrated tooling: `pillc pkg init|lock|check` (`compiler/tooling/pkg.pill` with FIPS 180-4 SHA-256 `pill.lock`), `@test fn` discovery & harness synthesis in `pillc test`, and LSP `textDocument/completion` in `compiler/tooling/lsp.pill`.
- Stdlib networking, HTTP/1.1, and structured concurrency foundations: `stdlib/async/runtime.pill`, `stdlib/http/http.pill`, `stdlib/net/tcp.pill`, and `stdlib/net/tcp_linux.pill`.

## [0.3.1] - 2026-12-26 (beta)

### Added

- `for i in lo..hi` and inclusive `for i in lo..=hi` loops with inferred signed/unsigned integer types, `break`/`continue`, automatic AVX2 vectorization of straight-line `for i in 0..n` loops, and fixed `for x in slice` lowering in the MIR backend.
- LSP editor support in `compiler/tooling/lsp.pill`: `textDocument/hover`, `textDocument/definition` (functions, structs, enums, fields, variants, parameters, and locals), `textDocument/documentSymbol`, and in-memory open document tracking (`didOpen`/`didChange`/`didSave`/`didClose`).
- Cross-platform stdlib file I/O and formatting: `stdlib/core/fmt.pill` (`FmtBuf`, `fmt_str`, `fmt_i64`, `fmt_u64`, `fmt_hex`, `fmt_bool`, `fmt_f64`), `stdlib/core/fs.pill` (Windows), and `stdlib/core/fs_linux.pill` (Linux), with automatic `_linux.pill` module resolution when building for Linux so identical `import std.core.io` / `std.core.fs` / `std.core.fmt` programs run on both Windows and Linux.
- Native Linux `pillc` (`compiler/support/core_linux.pill` + `fork`/`execve`/`wait4`/`chmod` syscall stubs in `compiler/backend/elf.pill`): `pillc` now runs natively on Linux x86-64 (`build`, `run`, `test`, `lsp`, `mir`) and self-hosts bit-for-bit identically across Windows cross-compile, Linux Stage 2, and Linux Stage 3.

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
