# Pill Memory & Concurrency Model (Draft Specification — v0.3.3 beta)

This document defines the memory safety, aliasing, and concurrency semantics of Pill.

## 1. Mutable Value Semantics (MVS) & Exclusivity

Pill enforces **aliasing-XOR-mutability** locally at every function call site without lifetime annotations or a garbage collector:

- **`let` (shared read-only borrow):** Any number of `let` projections of the same root variable may coexist simultaneously.
- **`inout` (exclusive mutable borrow):** Passing `inout x` (or `inout x.field`) requires exclusive access to `x` for the duration of the call. No other `let` or `inout` argument in the same call may alias the same root or overlapping projection.
- **`sink` (ownership transfer / move):** Passing `sink x` transfers ownership to the callee and invalidates `x` along all subsequent control-flow paths until reinitialized.

All MVS exclusivity and move rules are checked statically by `compiler/sema/mvs.pill`.

## 2. Safe Code vs. Raw Pointers

- Safe Pill values (`struct`, `enum`, slices `[T]`, `let`/`inout`/`sink` parameters) obey MVS exclusivity and never exhibit use-after-free or mutable aliasing.
- Raw pointers (`*T`, `*mut T`) are an explicit systems escape hatch for FFI, allocators, and SIMD/GPU kernels. Dereferencing or indexing a raw pointer requires the caller to uphold validity, alignment, and non-overlapping invariants (for vectorized loops on raw pointers, `compiler/mir/vectorize.pill` emits runtime overlap checks and falls back to scalar execution when pointers alias).

## 3. Effect Discipline (`/ no_alloc` & `@kernel`)

- Functions annotated with `/ no_alloc` are statically verified not to call heap allocators (`HeapAlloc`, `VirtualAlloc`, `malloc`, `calloc`, `realloc`, or transitive callees that allocate).
- Functions annotated with `@kernel` target GPU compute backends (SPIR-V, PTX) and must obey flat-value, `/ no_alloc` constraints.

## 4. C11 Memory Ordering, Hardware Atomics & Optimizer Barriers

Pill adopts the **C11 memory model** for atomic accesses (`std.sync.atomic`), using five ordering strengths:

| Constant | Value | Semantics |
|---|---|---|
| `ORDER_RELAXED` | `0` | Atomicity and per-location modification order only; no cross-location synchronization. |
| `ORDER_ACQUIRE` | `1` | Load barrier: subsequent reads/writes cannot be reordered before the load. |
| `ORDER_RELEASE` | `2` | Store barrier: preceding reads/writes cannot be reordered after the store. |
| `ORDER_ACQ_REL` | `3` | Combined acquire + release barrier on read-modify-write operations. |
| `ORDER_SEQ_CST` | `4` | Total global modification order across all `SeqCst` operations and fences. |

### x86-64 Hardware Instruction Mapping (Implemented)

On x86-64 (Total Store Order, TSO), Pill lowers `MOP_ATOMIC_*` and `MOP_FENCE` directly to:

| MIR Opcode | Ordering | x86-64 Instruction |
|---|---|---|
| `MOP_ATOMIC_LOAD` | all (`0..4`) | aligned `MOV` (load; 32-bit sign/zero-extended) |
| `MOP_ATOMIC_STORE` | `Relaxed`/`Release` | aligned `MOV` (store) |
| `MOP_ATOMIC_STORE` | `SeqCst` | `XCHG [ptr], reg` (implicitly locked full barrier) |
| `MOP_ATOMIC_XADD` | all (`0..4`) | `LOCK XADD [ptr], reg` (+ `MOVSXD` for signed `i32`) |
| `MOP_ATOMIC_XCHG` | all (`0..4`) | `XCHG [ptr], reg` (+ `MOVSXD` for signed `i32`) |
| `MOP_ATOMIC_CMPXCHG` | all (`0..4`) | `LOCK CMPXCHG [ptr], desired` (+ `MOVSXD` for signed `i32`) |
| `MOP_FENCE` | `0..3` | compiler barrier only (0 machine bytes on x86-64 TSO) |
| `MOP_FENCE` | `4` (`SeqCst`) | `MFENCE` |
| `MOP_FENCE` | `99` (`cpu_pause`) | `PAUSE` |

### MIR Optimizer Barrier Guarantees

Every MIR pass in `compiler/mir/` (`ir.pill`, `opt.pill`, `loops.pill`, `vectorize.pill`) treats all `MOP_ATOMIC_*` and `MOP_FENCE` instructions as **non-removable full memory barriers**:
- Dead-code elimination (`mir_dce`) never removes atomic operations or fences.
- Load/store forwarding (`mir_opt_load_fwd`) flushes all cached loads and stores (`elen = 0`) across every atomic operation and fence.
- Read-only promotion, SROA, BCE caching (`mir_bce`), GVN (`mir_gvn`), LICM (`mir_licm`), branch simplification (`mir_opt_branches`), and loop vectorization (`mir_vectorize`) never move, merge, eliminate, or vectorize across atomic operations or fences.
- Register allocation (`mir_x64.pill`) treats atomic pointer/value operands as escaped and disallows allocating short-lived `R11` across atomic ops.

### Platform Status & Honest Limitations

- **x86-64 (Windows PE32+ and Linux ELF64):** Implemented, disassembly-verified (`objdump -d`), optimizer-barrier verified, and multi-thread stress/litmus tested.
- **ARM64:** Hardware atomics are **not yet implemented** or tested on real ARM64 hardware. Do not claim ARM64 atomic correctness until `LDAR`/`STLR`/`CAS`/`DMB` lowering and real-hardware litmus tests pass.
