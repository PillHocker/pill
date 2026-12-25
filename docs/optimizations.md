# Compiler Optimizations

`pillc` runs a multi-pass SSA MIR optimizer (`compiler/mir/`) followed by a direct x86-64/AVX2/FMA3 code generator (`compiler/backend/mir_x64.pill`). Every pass can be disabled individually for debugging, benchmarking, or differential testing using `--no-pass=<name>` on `build`, `run`, `test`, `mir`, or `mir-stats`.

```text
pillc build --no-pass=vec program.pill -o program.exe
pillc build --no-pass=all program.pill -o program_unopt.exe
```

## Inspection Tools

- `pillc mir <file.pill>` — dump optimized, verified SSA MIR.
- `pillc mir --loops <file.pill>` — print dominator-based natural loops, nesting depth, canonical induction variables, and trip counts.
- `pillc mir --explain-vec <file.pill>` — print why each natural loop was or was not vectorized (vectorization factor, unroll factor, element type, and runtime alias checks).
- `pillc mir-stats <file.pill>` — print MIR function, block, instruction, and verification counts.

## MIR Optimization Passes

| Flag (`--no-pass=...`) | What it does | When it applies |
|---|---|---|
| `tail-rec` | Converts self-recursive tail calls (including accumulator patterns like `return x + f(...)`) into loops. | Direct self-recursive tail calls. |
| `const-fold` | Evaluates constant integer/float operations, algebraic identities, and constant branches at compile time. | Constant operands and known-condition branches. |
| `mem-opt` | Intra-block load-store and load-load forwarding on non-escaping allocas. | Redundant loads/stores to local stack slots. |
| `copy-prop` | Propagates SSA copies and simplifies redundant moves. | Copy chains across blocks. |
| `sroa` | Scalar Replacement of Aggregates: splits non-escaping struct/tuple allocas into per-field scalar allocas so they promote into registers. | Local aggregate allocas whose address does not escape and whose accesses align to fields. |
| `inline` | Cost-based function inlining with call-site constant propagation (IPCP). Supports `@inline` and `@noinline` attributes. | Non-recursive callees within the cost budget (or marked `@inline`); respects `@noinline` and call-site recursion limits. |
| `gvn` | Dominator-based Global Value Numbering: eliminates redundant pure expressions across dominating blocks. | Pure arithmetic, casts, and GEPs dominated by an identical computation. |
| `licm` | Loop-Invariant Code Motion: hoists loop-invariant pure expressions and invariant loads into the loop preheader. | Natural loops with a single preheader, capped by register pressure. |
| `rotate` | Recognizes shift-and-or bit-rotation idioms and lowers them to hardware `rol`/`ror`. | `(x << k) \| (x >> (W - k))` patterns (32-bit and 64-bit). |
| `vec` | General 256-bit AVX2/FMA3 loop vectorizer (`compiler/mir/vectorize.pill`): vectorizes unit-step innermost loops with consecutive memory accesses, reductions, FMA (`add + mul`), 64-bit integer multiply (or 32-bit narrowing when proven `u8`-bounded), runtime pointer-overlap alias checks, scalar tail epilogues, and masked `if`-conversion for byte-predicate counting loops. | Innermost unit-step loops without calls; float reductions require `@fast_math` on the enclosing function to opt into reassociation. |
| `dse` | Dead Store Elimination: removes overwritten or unread stores to non-escaping allocas. | Local allocas whose stores are never observed. |
| `cfg` | Control-Flow Graph simplification: merges trivial blocks, removes unreachable blocks, and threads unconditional jumps. | Redundant or unreachable basic blocks. |
| `dce` | Worklist-based Dead Code Elimination: removes pure instructions with zero uses. | Unused pure SSA values. |
| `hoist-params` | Hoists parameter reloads out of hot loops where safe. | Loop bodies reloading unchanged parameter slots. |

## Backend Optimizations (`mir_x64.pill`)

| Flag (`--no-pass=...`) | What it does | When it applies |
|---|---|---|
| `xmm-promo` | Promotes hot `f32`, `f64`, and 256-bit vector allocas into XMM/YMM registers (`xmm2..xmm15`, with Win64 callee-saved preservation across calls), emits scalar FMA3 (`vfmadd*`) and direct XMM comparisons/branches. | Scalar float and vector allocas in leaf and non-leaf functions. |
| `div-strength` | Replaces constant integer division and remainder by shifts (powers of two, with signed fixup) or Hacker's Delight magic multiplication (32/64-bit signed & unsigned). | Integer `/` and `%` with a compile-time constant divisor. |
| `cond-inc` | Lowers `if cond { n += 1 }` on register-promoted counters into branchless flag arithmetic (`adc`/`sbb`/`setcc + add`). | Single-predecessor increment side blocks. |
| `avx2-loops` | Legacy pass flag retained for CLI compatibility (general vectorization is controlled by `vec`). | N/A (replaced by `vec`). |
| `all` | Disables all MIR and backend optimization passes listed above. | Differential testing and unoptimized baseline measurements. |

## Additional Always-On Backend Lowerings

- **Register allocation:** Reverse Post-Order (RPO) loop-weighted linear scan for GPRs (`rax..r15`) and XMM/YMM registers (`xmm2..xmm15` / `ymm2..ymm15`), with caller-saved preference for values that do not cross calls.
- **Small-aggregate register ABI:** Structs and enums up to 16 bytes pass and return in up to two registers (RAX+RDX on SysV, RAX/XMM on Win64 where applicable).
- **Addressing & control flow:** Scaled `[base + idx*scale + disp]` memory operands, loop-header bottom-test rotation, branchless `cmov` for cheap pure-ALU diamonds, and early-return fast paths that skip prologue/epilogue setup.
- **Startup CPUID check:** Emits a baseline x86-64 check at program entry verifying OSXSAVE, AVX, FMA3, XGETBV XMM/YMM state, and AVX2; exits cleanly with status 1 and a stderr message on older CPUs rather than crashing with `SIGILL`.
