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

* **Memory safety without lifetime annotations:** Mutable Value Semantics (`let`, `inout`, `sink`) enforce aliasing-XOR-mutability locally at every call site. No garbage collector, no `'a` lifetime parameters in structs, and no hidden deep copies.
* **Algebraic effects without function coloring:** Declare capabilities with `effect` and `/ Effect` clauses, swap handlers lexically with `with` blocks via stack-allocated evidence vtables (real indirect `call` dispatch, zero global state, zero heap allocation), and verify hot paths statically with `/ no_alloc`.
* **First-class `comptime`:** Compile-time blocks and `@size_of` / `@align_of` execute on an embedded stack-based bytecode VM and fold directly into native machine-code immediates.
* **Generics & zero-overhead projections:** Built-in `Vec[T]`, `Option[T]`, `Result[T, E]`, user-defined generic `struct` / `enum` / `fn` monomorphization, and inlined `subscript` / `yield` projections.
* **Hardware-first, zero external dependencies:** Self-hosted compiler with its own x86-64 / AVX2 / FMA3 encoder, RPO loop-weighted linear-scan register allocator, optimizing SSA MIR pipeline, direct Windows PE32+ (with dynamic multi-DLL C ABI FFI) and static Linux ELF64 emitters, and a built-in LSP server — no LLVM, no C/C++ toolchain, and no external linker.

---

## Quick Start

You need Windows x64 and [Go](https://go.dev/dl/) 1.22 or newer to build the first stage.

```powershell
git clone https://github.com/PillHocker/pill.git
cd pill
.github/scripts/bootstrap.ps1 -Out pillc.exe
./pillc.exe run examples/hello.pill
```

To build a Linux program from Windows:

```powershell
./pillc.exe build --target linux examples/hello_linux.pill -o hello
```

> Pill is at version 0.3 and changes actively.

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

### Linux, against Blood, GCC, Clang and Go

![Run times of six main benchmarks on Linux (30-run medians). Pill is fastest on count_bytes (9.3 ms), mat_loop (2.3 ms), simd_dot (2.9 ms), and http_parse (33.1 ms), second on arena_graph (73.3 ms) and fib (72.1 ms), and faster than Blood's default build on all 6.](benchmarks/images/linux-suite.png)

### Altered programs and untuned probes

![On three altered programs and sixteen untuned probes (30-run medians), Pill beats GCC and Clang on count_bytes_lt11, count_bytes_two, hashmap, saxpy, collatz, and mix, matches C on crc32, mandel, and nbody, and trails C on matmul, strsearch, tokenize, base64, structs, sieve, bintree, qsort, and nqueens.](benchmarks/images/linux-gaps.png)

### Windows, against Go and Rust

![Pill compiles each program in about 14 ms, against roughly 200 ms for Rust and 270 ms for Go. Run times are close to the faster of the two.](benchmarks/images/windows.png)

Numbers: [Linux](benchmarks/results/linux.json), [Windows](benchmarks/results/windows.json). To reproduce them, see [Contributing](CONTRIBUTING.md#updating-the-benchmark-images).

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

- The compiler builds itself, and stages 2 and 3 are byte-identical. CI checks this on every change.
- Windows PE32+ and static Linux ELF64 output, with no external linker or C library
- Optimizer: constant folding, copy propagation, load/store forwarding, dead code removal, small-function inlining, tail calls to loops, linear-scan register allocation
- Generics, `Option`, `Result` and `?`, effects and handlers, `/ no_alloc`, `comptime`, `subscript`/`yield`, `f32`/`f64`, AVX2 and FMA3 intrinsics
- Exclusivity and move checking for `let`, `inout` and `sink`
- C functions from DLLs, through `extern "dll"`
- Language server with live error messages
- [Standard library](stdlib/): arena, math, SIMD, sort, strings, I/O, `Vec` and `HashMap`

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
