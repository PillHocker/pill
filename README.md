<p align="center">
  <img src="editors/vscode-pill/icons/pill-icon.svg" alt="Pill Language Logo" width="110" height="110" />
</p>

<h1 align="center">Pill</h1>

<p align="center">
  <strong>A zero-dependency, self-hosted systems language with Mutable Value Semantics, algebraic effects, staged <code>comptime</code>, and direct native x86-64/AVX2 codegen.</strong>
</p>

<p align="center">
  <a href="https://github.com/PillHocker/pill/actions/workflows/ci.yml"><img src="https://github.com/PillHocker/pill/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="#status"><img src="https://img.shields.io/badge/status-self--hosted%20(stage%203)-6492B8?style=flat-square" alt="Status: Self-Hosted (Stage 3)" /></a>
  <a href="#editor-support"><img src="https://img.shields.io/badge/extension-.pill-6492B8?style=flat-square" alt="File Extension: .pill" /></a>
  <a href="#compiler-architecture"><img src="https://img.shields.io/badge/backend-native%20x86--64%20(no%20LLVM)-6492B8?style=flat-square" alt="Backend: Native x86-64" /></a>
  <a href="#license"><img src="https://img.shields.io/badge/license-Apache--2.0-6492B8?style=flat-square" alt="License: Apache-2.0" /></a>
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#a-quick-taste-of-pill">Language tour</a> ·
  <a href="#benchmarks">Benchmarks</a> ·
  <a href="#compiler-architecture">Architecture</a>
</p>

---

## Why Pill?

Modern systems and AI teams pay a four-language tax: **Python** for iteration speed, **Go** for fast builds and concurrency, **Rust** for memory safety without a GC, and **C++** for bare-metal layout and SIMD control.

Pill aims to collapse those cliffs into a single coherent language:

* **Local aliasing-XOR-mutability without lifetime annotations:** Mutable Value Semantics (`let`, `inout`, `sink`) enforce local exclusivity and move checking at every call site with no garbage collector and no `'a` lifetime parameters. *(Full memory safety — slice bounds checks, use-after-free prevention, and local-pointer escape rejection — is not complete yet and is the next milestone.)*
* **Algebraic effects without function coloring:** Declare capabilities with `effect` and `/ Effect` clauses, swap handlers lexically with `with` blocks via stack-allocated evidence vtables (real indirect `call` dispatch, zero global state, zero heap allocation), and verify hot paths statically with `/ no_alloc`.
* **First-class `comptime`:** Compile-time blocks and `@size_of` / `@align_of` execute on an embedded stack-based bytecode VM and fold directly into native machine-code immediates.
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

## A Quick Taste of `.pill`

### 1. Typed Errors, Named Variant Args & `?` Propagation
```pill
enum ParseErr {
    Empty,
    BadByte(pos: usize, code: u8),
}

fn parse_digit(b: u8) -> Result[u16, ParseErr] / no_alloc {
    if b < b'0' or b > b'9' {
        return Err(BadByte(code: b, pos: 3)) // named & reordered args supported
    }
    return Ok(u16(b - b'0'))
}

fn parse_two_digits(a: u8, b: u8) -> Result[i64, ParseErr] / no_alloc {
    let hi = parse_digit(a)?
    let lo = parse_digit(b)?
    return Ok(i64(hi) * 10 + i64(lo))
}
```

### 2. Algebraic Effects & Lexical `with` Handlers
```pill
effect Math {
    fn combine(a: i64, b: i64) -> i64
    fn scale(x: i64) -> i64
}

fn add_op(a: i64, b: i64) -> i64 { return a + b }
fn mul_op(a: i64, b: i64) -> i64 { return a * b }
fn dbl(x: i64) -> i64 { return x * 2 }
fn tri(x: i64) -> i64 { return x * 3 }

fn compute(a: i64, b: i64) -> i64 / Math {
    return Math.scale(Math.combine(a, b))
}

fn main() -> i32 {
    with Math(add_op, dbl) {
        let outer = compute(3, 4) // 14
        with Math(mul_op, tri) {
            let inner = compute(3, 4) // 36
        }
        let restored = compute(5, 6) // 22 (outer handler automatically restored)
    }
    return 0
}
```

### 3. Staged `comptime`, User-Defined Generics & `subscript` / `yield`
```pill
struct Box[T] { val: T }

fn wrap[T](v: T) -> Box[T] {
    return Box[T] { val: v }
}

subscript vec_at(v: inout Vec[i64], idx: usize) -> inout i64 {
    yield inout v.ptr[idx]
}

fn main() -> i32 / no_alloc {
    let sum = comptime {
        var acc: i64 = 0
        var i: i64 = 1
        while i <= 10 {
            acc += i
            i += 1
        }
        acc
    } // folded at compile time to 55 on the bytecode VM
    let vec_bytes = @size_of(Vec[i64]) // 24
    let b = wrap[i64](sum + i64(vec_bytes))
    return i32(b.val) // 79
}
```

---

## Benchmarks

### Linux x86-64: Pill vs C (GCC/Clang), C++ (G++), Rust, Blood, and Go

Across all 25 public benchmarks (20-run interleaved medians on AMD Ryzen 5 5500GT, process startup included, all exit codes verified identical), Pill's zero-dependency native compiler (no LLVM) achieves a geometric mean speedup of **1.04× vs C (GCC)**, **1.04× vs Rust**, **1.39× vs Blood**, and **2.05× vs Go**, while trailing **C++ (G++) by 4.5%** and **C (Clang) by 11.9%** across the full 25-program set (and leading all 6 languages on the 9-program main suite).

![Pill vs C, C++, Rust, Blood and Go on 8 featured Linux benchmarks (Fibonacci, byte counting, matrix integer loops, 2D f64 matrix multiply, dot product, f64 SAXPY, HTTP request parsing, and arena graph traversal).](benchmarks/images/linux-suite.png)

### Altered variants and 16 untuned probes

![On 3 altered suite variants and 16 untuned probes, Pill is competitive with C, C++, and Rust across most probes while trailing on base64, tokenize, strsearch, and sieve.](benchmarks/images/linux-gaps.png)

### Windows x64: Compile time, run time, and binary size vs Rust and Go

![On Windows x64, Pill compiles each benchmark in 7-19 ms (10-35x faster than Rust at ~200 ms and Go at ~245 ms) into 2.5-3.1 KB native PE32+ executables (vs ~125 KB for Rust and ~2.2 MB for Go), while matching or beating both on run time.](benchmarks/images/windows.png)

Full data: [Linux](benchmarks/results/linux.json), [Windows](benchmarks/results/windows.json). To reproduce or regenerate the charts, see [Contributing](CONTRIBUTING.md#updating-the-benchmark-images).

---

## Compiler Architecture

`compiler/` is a self-hosted, 20-file Pill compiler verified bit-for-bit across a 3-stage bootstrap (`SHA256(Stage2) == SHA256(Stage3)`):

```
compiler/
├── main.pill                 CLI driver (build, run, test, check, lsp, fmt, stats, mir, mir-stats, phase2-demo, version)
├── support/core.pill         Win32 kernel32 primitives, buffers, file I/O, JSON/LSP diagnostics, CLI arg parsing
├── frontend/
│   ├── token.pill            Flat POD tokens, keywords & compound ops (%=, &=, |=, ^=)
│   ├── lexer.pill            Single-pass lexer (ints, floats, bytes, strings, Pill-1 keywords)
│   ├── ast.pill              Flat-arena AST (56-byte nodes), interned names, AST cloning/substitution
│   └── parser.pill           Pratt parser (generics, ?, comptime, @size_of/@align_of, effect/with, extern "dll", subscript/yield)
├── sema/
│   ├── types.pill            TypeEnv, generic monomorphization, named variant args, effects, / no_alloc checker, extern DLLs
│   └── mvs.pill              Local Mutable Value Semantics exclusivity & move checker (103 tests)
├── vm/bytecode.pill          Embedded stack bytecode VM & comptime AST folder
├── effects/lower.pill        Evidence-passing & / no_alloc MIR lowering helpers
├── mir/
│   ├── ir.pill               SSA MIR builder, const fold, mem2mem forwarding, copy prop, SROA, cost-based inlining, GVN, LICM, tail recursion, CFG opt, DCE, verifier
│   ├── loops.pill            Dominator tree, natural loop detection, canonical IV & trip-count analysis (`--loops`)
│   └── vectorize.pill        General 256-bit AVX2/FMA3 loop vectorizer with runtime alias checks & masked byte predicates (`--explain-vec`)
├── tooling/lsp.pill          Built-in zero-dependency LSP server over stdio (initialize, didOpen/Change/Save, publishDiagnostics)
└── backend/
    ├── x64.pill              Direct x86-64 / SSE / AVX2 / FMA3 machine-code encoder
    ├── regalloc.pill         Loop-weighted callee-saved GPR register allocator (AST backend)
    ├── pe.pill               Direct PE32+ executable emitter (dynamic multi-DLL imports, no external linker)
    ├── elf.pill              Static zero-libc Linux ELF64 ET_EXEC emitter & x86-64 syscall trampolines
    ├── codegen.pill          Optional legacy AST -> x86-64 backend (`pillc build --ast`)
    └── mir_x64.pill          Default SSA MIR -> x86-64/AVX2/FMA3 backend (RPO linear scan, XMM/YMM regalloc, peepholes, Win64 & SysV ABI, startup AVX2 CPUID check)
```

See [docs/optimizations.md](docs/optimizations.md) for a complete list of optimization passes and `--no-pass=<name>` flags.

### CLI Usage

```text
pillc build     [--target windows|linux] [--ast|--mir] <file.pill> [-o <output>]
pillc run       <file.pill>                     # Compile with default MIR backend & execute
pillc test      <file.pill>                     # Compile & execute native test binary (exit 0 = PASS)
pillc check     [--json] <file.pill>            # Lex, parse, type/effect/no_alloc & MVS check
pillc lsp                                       # Built-in JSON-RPC Language Server over stdio
pillc fmt       <file.pill>                     # Normalize formatting in-place
pillc stats     <file.pill>                     # Print frontend/sema/MVS counts
pillc mir       <file.pill>                     # Dump optimized, verified SSA MIR
pillc mir-stats <file.pill>                     # Print MIR optimization & verification counts
pillc phase2-demo                               # Run bytecode VM, effect lowering & MIR demo
pillc version                                   # Print compiler version & supported targets
```

---

## Status

**Works today**

- The compiler builds itself on both Windows and Linux, and stages 2 and 3 are byte-identical (`pillc.exe` and native Linux ELF64 `pillc`). CI checks this on every change.
- Windows PE32+, static Linux ELF64 (`x64-linux`, `arm64-linux`, `riscv64-linux`), signed macOS ARM64 Mach-O (`arm64-macos`), WebAssembly (`wasm32`), and GPU compute (`spirv`, `ptx`) output, with no external linker or C library, plus `-g` DWARF `.debug_line` debug info on ELF64
- ARM64 backend (`arm64-linux`, `arm64-macos`) with `f64`/`f32` FP, structs, `ply` indirect `BLR` dispatch, `.rdata` strings, Linux/macOS syscalls, `x19`–`x28` local promotion, `x12`–`x15` temp allocation, and 2×128-bit AArch64 NEON SIMD vectorization
- Signature keywords `ply` (lexical algebraic effects with devirtualization and entry-block vtable hoisting), `plow` (alias-free AVX2/NEON SIMD loops), and `pea` (statically verified transitive `/ no_alloc` capsules)
- Real zero-libc Linux TCP (`std.net.tcp_linux`) and Winsock2 Windows TCP (`std.net.tcp`) + HTTP/1.1 (`std.http.http`) servers verified live over loopback TCP
- Optimizer: constant folding, copy propagation, load/store forwarding, SROA, cost-based inlining, GVN, LICM, dead code removal, tail calls to loops, linear-scan GPR/XMM/YMM register allocation, and a general 256-bit AVX2/FMA3 loop vectorizer
- Generics, `for i in lo..hi` / `lo..=hi`, `Option`, `Result` and `?`, effects and handlers, `/ no_alloc`, `comptime`, `subscript`/`yield`, `f32`/`f64`, AVX2 and FMA3 intrinsics
- Exclusivity and move checking for `let`, `inout` and `sink`
- C functions from DLLs through `extern "dll"` and direct C99 header imports via `import c "header.h"`
- Language server (`pillc lsp`) with live diagnostics, hover, go to definition, document symbols, and completion, plus `pillc pkg` (`pill.toml`/`pill.lock`) and `@test fn` discovery
- [Standard library](stdlib/): cross-platform I/O (`std.core.io`), files (`std.core.fs`), formatted text (`std.core.fmt`), crypto (`std.crypto.sha256`), strided tensors (`std.gpu.tensor`), async scope (`std.async.runtime`), HTTP/1.1 (`std.http.http`), TCP (`std.net.tcp`), arena, math, SIMD, sort, strings, `Vec` and `HashMap`

Changes are listed in the [changelog](CHANGELOG.md).

### Running the Tests

```powershell
cd bootstrap
go test -count=1 -v ./...
```

---

## Editor Support

- VS Code extension (syntax highlighting & language config): [`editors/vscode-pill/`](editors/vscode-pill/)
- Tree-sitter grammar: [`editors/tree-sitter-pill/`](editors/tree-sitter-pill/)

---

## Contributing

Bug reports, slow programs and pull requests are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md); report security problems as described in [SECURITY.md](SECURITY.md).

---

## License

Licensed under [Apache-2.0](LICENSE).
