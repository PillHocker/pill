# Pill Safety-Critical Qualification Kit (`pill-safe`, v0.3.4 beta)

This guide describes the `pill-safe` deterministic subset and traceability workflow for safety-critical systems (DO-178C / ISO 26262).

## 1. The `pill-safe` Subset

Invoke `pillc build --cert <file.pill> -o <out>` (or `pillc mir --cert <file.pill>`) to enforce `pill-safe` rules:

- **Zero Dynamic Allocation:** Every user-defined function is statically checked via `node_calls_alloc` to confirm zero calls to heap allocators (`HeapAlloc`, `VirtualAlloc`, `malloc`, `calloc`, `realloc`).
- **Mutable Value Semantics Exclusivity:** All borrows and ownership transfers are statically verified by `compiler/sema/mvs.pill`.
- **Reproducible Compiler Provenance:** `pillc` is verified bit-for-bit across a 3-stage self-hosting bootstrap (`SHA256(Stage2) == SHA256(Stage3)`) with zero external C/C++/LLVM dependencies.

## 2. Source-to-MIR Traceability Matrix

When `--cert` is enabled, `pillc` emits a JSON traceability matrix (`profile: "pill-safe-v1"`) mapping every function name to its source file, line number, `no_alloc` verification status, MIR basic block count, and MIR instruction count for audit trails.
