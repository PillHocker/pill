<p align="center">
  <img src="editors/vscode-pill/icons/pill-icon.svg" alt="Pill Language Logo" width="110" height="110" />
</p>

<h1 align="center">Pill</h1>

<p align="center">
  <strong>A zero-dependency, self-hosted systems language with Mutable Value Semantics, algebraic effects, staged <code>comptime</code>, and direct native x86-64/AVX2 codegen.</strong>
</p>

<p align="center">
  <a href="https://github.com/PillHocker/pill/actions/workflows/ci.yml"><img src="https://github.com/PillHocker/pill/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="#status--roadmap"><img src="https://img.shields.io/badge/status-self--hosted%20(stage%203)-6492B8?style=flat-square" alt="Status: Self-Hosted (Stage 3)" /></a>
  <a href="#editor-support"><img src="https://img.shields.io/badge/extension-.pill-6492B8?style=flat-square" alt="File Extension: .pill" /></a>
  <a href="#compiler-architecture"><img src="https://img.shields.io/badge/backend-native%20x86--64%20(no%20LLVM)-6492B8?style=flat-square" alt="Backend: Native x86-64" /></a>
  <a href="#license"><img src="https://img.shields.io/badge/license-Apache--2.0-6492B8?style=flat-square" alt="License: Apache-2.0" /></a>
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

Median compile and run times from [`benchmarks/run.ps1`](benchmarks/run.ps1) on Windows x64 (all checksums match Go and Rust identically):

| Benchmark | Pill compile | Go compile | Rust (`-O`) compile | Pill run | Go run | Rust run | Pill bin | Go bin | Rust bin |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `http_parse` | **40.28 ms** | 350.85 ms | 1,934.78 ms | 87.64 ms | 52.22 ms | 56.14 ms | **2,560 B** | 2,213,888 B | 124,928 B |
| `arena_graph` | **125.06 ms** | 328.37 ms | 292.10 ms | 64.12 ms | 54.17 ms | 93.31 ms | **2,560 B** | 2,213,888 B | 124,416 B |
| `mat_loop` | **60.20 ms** | 269.74 ms | 211.34 ms | 24.92 ms | 26.98 ms | 11.13 ms | **2,048 B** | 2,212,864 B | 124,416 B |
| `simd_dot` (AVX2) | **9.19 ms** | 318.36 ms | 258.32 ms | **9.29 ms** | 19.25 ms | 12.48 ms | **2,560 B** | 2,213,888 B | 125,440 B |

---

## Compiler Architecture

`compiler/` is a self-hosted, 18-file Pill compiler verified bit-for-bit across a 3-stage bootstrap (`SHA256(Stage2) == SHA256(Stage3)`):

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
├── mir/ir.pill               SSA MIR builder, const fold & algebraic ids, mem2mem forwarding, copy prop, CFG opt, DCE, verifier
├── tooling/lsp.pill          Built-in zero-dependency LSP server over stdio (initialize, didOpen/Change/Save, publishDiagnostics)
└── backend/
    ├── x64.pill              Direct x86-64 / SSE / AVX2 / FMA3 machine-code encoder
    ├── regalloc.pill         Loop-weighted callee-saved GPR register allocator (AST backend)
    ├── pe.pill               Direct PE32+ executable emitter (dynamic multi-DLL imports, no external linker)
    ├── elf.pill              Static zero-libc Linux ELF64 ET_EXEC emitter & x86-64 syscall trampolines
    ├── codegen.pill          Optional legacy AST -> x86-64 backend (`pillc build --ast`)
    └── mir_x64.pill          Default SSA MIR -> x86-64/AVX2 backend (RPO linear scan, mem2reg, peepholes, Win64 & SysV ABI)
```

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

## Status & Roadmap

### Implemented & Verified
- Bit-for-bit 3-stage self-hosted bootstrap (`SHA256=59f76af5587abea6ff84d22599d12c4ff015853d14717595217460c2fcb51b63`)
- Self-check across 18 compiler files (759 functions, 143,500 tokens, 109,612 AST nodes, 9,797 MVS call checks, 19,511 move checks, 0 errors)
- Compiler self-MIR lowering & optimization (745 funcs, 10,973 blocks, 108,150 insts, 12,530 folded, 8,609 DCE removed, 0 verify errors)
- 103/103 MVS exclusivity & move-checking tests
- Default optimizing SSA MIR → x86-64/AVX2/FMA3 backend (`mir_x64.pill`) with scalar alloca promotion (`mem2reg`), RPO loop-weighted linear-scan register allocation with spill-slot reuse, algebraic identities, constant `br_cond` folding, local store-to-load/load-to-load forwarding (`mir_mem_opt`), copy propagation, CFG jump threading & dead-block elimination (`mir_opt_cfg`), DCE, and peepholes
- Windows PE32+ emitter with dynamic multi-DLL C ABI FFI (`extern "dll"` / `extern "C" from "dll"`, XMM float args/returns)
- Static zero-libc Linux ELF64 backend (`--target linux`, SysV AMD64 ABI & raw syscall trampolines, verified executing on WSL Ubuntu)
- Compound bitwise & modulo assignments (`%=`, `&=`, `|=`, `^=`)
- Built-in zero-dependency LSP server (`pillc lsp`) with real-time `textDocument/publishDiagnostics`
- Built-in generics (`Vec[T]`, `Option[T]`, `Result[T, E]`), user-defined generic `struct`/`enum`/`fn` monomorphization, named/reordered variant args, `?` error propagation, `effect`/`with`/`/ no_alloc`, staged `comptime { ... }`, `@size_of`/`@align_of`, `subscript`/`yield`, `f32`/`f64`, and 256-bit AVX2/FMA3 intrinsics
- Standard library modules in [`stdlib/`](stdlib/): `std.core.arena`, `std.core.math`, `std.core.simd`, `std.core.sort`, `std.core.str`, `std.alloc.vec`, `std.alloc.hashmap`

### Next Up
- **LSP & editor integration:** Add `hover`, `gotoDefinition`, and `documentSymbol` to `compiler/tooling/lsp.pill`, and wire `editors/vscode-pill/` to launch `pillc lsp`.
- **More targets & optimizer passes:** ARM64 (AArch64) backend, Linux `pillc run` / dynamic ELF64 linking, interprocedural inlining, and loop-invariant code motion (LICM).
- **Language & stdlib growth:** `for i in lo..hi` ranges, cross-platform `std.io.fs`, and formatted string/CLI helpers.

### Running Tests

```powershell
cd bootstrap
go test -count=1 -v ./...
```

---

## Editor Support

- VS Code extension (syntax highlighting & language config): [`editors/vscode-pill/`](editors/vscode-pill/)
- Tree-sitter grammar: [`editors/tree-sitter-pill/`](editors/tree-sitter-pill/)

---

## License

Licensed under **Apache-2.0**.
