<p align="center">
  <img src="editors/vscode-pill/icons/pill-icon.svg" alt="Pill Language Logo" width="110" height="110" />
</p>

<h1 align="center">Pill</h1>

<p align="center">
  <a href="https://github.com/PillHocker/pill/actions/workflows/ci.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/PillHocker/pill/ci.yml?style=flat&label=CI&logo=github&labelColor=1b1f23" alt="CI" />
  </a>
  <a href="#why-pill">
    <img src="https://img.shields.io/badge/status-self--hosted%20(stage%203)-1F6E6A?style=flat&labelColor=1b1f23" alt="Status: Self-Hosted (Stage 3)" />
  </a>
  <a href="editors/vscode-pill/README.md">
    <img src="https://img.shields.io/badge/extension-.pill-1F6E6A?style=flat&labelColor=1b1f23" alt="File Extension: .pill" />
  </a>
  <a href="#cli-usage">
    <img src="https://img.shields.io/badge/backend-native%20x86--64%20(no%20LLVM)-1F6E6A?style=flat&labelColor=1b1f23" alt="Backend: Native x86-64" />
  </a>
  <a href="#license">
    <img src="https://img.shields.io/badge/license-Apache--2.0-1F6E6A?style=flat&labelColor=1b1f23" alt="License: Apache-2.0" />
  </a>
</p>

<p align="center">
  <a href="#quick-start"><kbd> Quick start </kbd></a>&nbsp;
  <a href="#why-pill"><kbd> Language tour </kbd></a>&nbsp;
  <a href="#benchmarks"><kbd> Benchmarks </kbd></a>&nbsp;
  <a href="#cli-usage"><kbd> Architecture </kbd></a>
</p>

## Why Pill?

Modern systems and AI teams pay a four-language tax: **Python** for iteration speed, **Go** for fast builds and concurrency, **Rust** for memory safety without a GC, and **C++** for bare-metal layout and SIMD control.

Pill aims to collapse those cliffs into a single coherent language:

* **Memory safety outside `unsafe` (single-threaded):** Mutable Value Semantics (`let`, `inout`, `sink`) enforce local exclusivity, affine ownership with automatic `@drop` (branch-aware drop flags and reverse-declaration field drop order), and view provenance with NLL invalidation — with no garbage collector and no `'a` lifetime parameters. Safe code also gets checked slice/subslice bounds (hoisted out of vectorizable `plow` loops), checked division/modulo, `unsafe` gating, indirect local-pointer escape rejection, static PIE/W^X/NX (Linux ELF64) and high-entropy ASLR/DEP/NO_SEH (Windows PE32+), and a `--check-memory` guard-page allocator mode. Verified against 13 attack classes, 40 pass / 40 reject view cases, `10,000` Windows + `400` Linux random safe scenarios under `--check-memory`, and `500` single-rule-breaker attacks (`0` faults / `0` escapes). *(Still open: `defer` for non-memory cleanup, an independent external security audit, and Stage 4 thread-safety.)*
* **Algebraic effects without function coloring:** Declare capabilities with `effect` and `/ Effect` clauses, swap handlers lexically with `with` blocks via stack-allocated evidence vtables (real indirect `call` dispatch, zero global state, zero heap allocation), and verify hot paths statically with `/ no_alloc`.
* **First-class `comptime` & `const`:** Compile-time `const` declarations (integers, floats, strings, arrays, lazy cross-references with cycle checks), `comptime` blocks, and `@size_of` / `@align_of` execute on an embedded stack-based bytecode VM and fold directly into native machine-code immediates.
* **Fixed arrays & exhaustive `match`:** Stack-allocated `[T; N]` fixed arrays (literals, single-eval repeats `[v; N]`, slicing with bounds/view checks, reverse-order `@drop`) and exhaustive `match` expressions with Maranget missing-pattern diagnostics, ranges (`..`/`..=`), OR-patterns (`|`), nested variant/struct/array patterns, and `if` guards.
* **Generics & zero-overhead projections:** Built-in `Vec[T]`, `Option[T]`, `Result[T, E]`, user-defined generic `struct` / `enum` / `fn` monomorphization, and inlined `subscript` / `yield` projections.
* **Hardware-first, zero external dependencies:** Self-hosted compiler with its own x86-64 / AVX2 / FMA3 encoder, RPO loop-weighted linear-scan register allocator, optimizing SSA MIR pipeline, direct Windows PE32+ (with dynamic multi-DLL C ABI FFI) and static Linux ELF64 emitters, and a built-in LSP server — no LLVM, no C/C++ toolchain, and no external linker.

---

## Quick Start

You need Windows x64 or Linux x64 and [Go](https://go.dev/dl/) 1.22 or newer to build the first stage.

**Windows:**

```powershell
git clone https://github.com/PillHocker/pill.git
cd pill
.github/scripts/bootstrap.ps1 -Out pillc.exe
./pillc.exe run examples/hello.pill
```

**Linux (native, zero Windows required):**

```bash
git clone https://github.com/PillHocker/pill.git
cd pill
bash .github/scripts/bootstrap.sh -o ./pillc
./pillc run examples/hello.pill
```

> Pill is in beta (`0.3.10`); `1.0.0` is reserved for the official launch.

---



## Benchmarks

### Linux x86-64: Pill vs C (GCC/Clang), C++ (G++), Rust, Blood, and Go

Across all 25 public benchmarks (20-run interleaved medians on Linux x86-64, process startup included, all exit codes verified identical), Pill's zero-dependency native compiler (no LLVM) achieves a geometric mean speedup of **1.04× vs C (GCC)**, **1.04× vs Rust**, **1.39× vs Blood**, and **2.05× vs Go**, while trailing **C++ (G++) by 4.5%** and **C (Clang) by 11.9%** across the full 25-program set (and leading all 6 languages on the 9-program main suite).

![Pill vs C, C++, Rust, Blood and Go on 8 featured Linux benchmarks (Fibonacci, byte counting, matrix integer loops, 2D f64 matrix multiply, dot product, f64 SAXPY, HTTP request parsing, and arena graph traversal).](benchmarks/images/linux-suite.png)

### Altered variants and 16 untuned probes

![On 3 altered suite variants and 16 untuned probes, Pill is competitive with C, C++, and Rust across most probes while trailing on base64, tokenize, strsearch, and sieve.](benchmarks/images/linux-gaps.png)

### Windows x64: Compile time, run time, and binary size vs Rust and Go

![On Windows x64, Pill compiles each benchmark in 7-19 ms (10-35x faster than Rust at ~200 ms and Go at ~245 ms) into 2.5-3.1 KB native PE32+ executables (vs ~125 KB for Rust and ~2.2 MB for Go), while matching or beating both on run time.](benchmarks/images/windows.png)

Full data: [Linux](benchmarks/results/linux.json), [Windows](benchmarks/results/windows.json), and [`pilldb` embedded storage engine vs SQLite 3.46.1](benchmarks/db/README.md). To reproduce or regenerate the charts, see [Contributing](CONTRIBUTING.md#updating-the-benchmark-images).

---


### CLI Usage

```text
pillc build     [--target windows|linux] [--ast|--mir] [--check-memory] <file.pill> [-o <output>]
pillc run       [--check-memory] <file.pill>    # Compile with default MIR backend & execute
pillc test      [--check-memory] <file.pill>    # Compile & execute native test binary (exit 0 = PASS)
pillc check     [--json] [--unsafe-report] <file.pill> # Lex, parse, type/effect/no_alloc & MVS check
pillc lsp                                       # Built-in JSON-RPC Language Server over stdio
pillc fmt       <file.pill>                     # Normalize formatting in-place
pillc stats     <file.pill>                     # Print frontend/sema/MVS counts
pillc mir       <file.pill>                     # Dump optimized, verified SSA MIR
pillc mir-stats <file.pill>                     # Print MIR optimization & verification counts
pillc phase2-demo                               # Run bytecode VM, effect lowering & MIR demo
pillc version                                   # Print compiler version & supported targets
```

---


## Contributing

Bug reports, slow programs and pull requests are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md); report security problems as described in [SECURITY.md](SECURITY.md).

---

## License

Licensed under [Apache-2.0](LICENSE).
