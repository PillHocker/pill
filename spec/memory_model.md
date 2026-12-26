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

## 4. Structured Concurrency & Memory Ordering

- **Structured Scopes (`std.async.runtime`):** Tasks spawned within an `AsyncScope` are guaranteed to complete or transition to `cancelled` before the scope exits.
- **Happens-Before:** Spawning a task happens-before its body executes; completing a task happens-before observing its result after scope join; setting `async_cancel` happens-before any subsequently polled task observes cancellation.
- **Atomic Orderings (reserved for multi-threaded runtimes):** `Relaxed` (atomicity only), `Acquire` (prevents later reads/writes from moving before the load), `Release` (prevents earlier reads/writes from moving after the store), and `SeqCst` (total global modification order).
