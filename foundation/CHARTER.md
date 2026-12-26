# Pill Foundation Charter

The Pill Project is stewarded to preserve four permanent engineering invariants:

1. **Zero External Dependencies:** The self-hosted compiler (`compiler/`) and core standard library (`stdlib/`) build and bootstrap with zero LLVM, C/C++ toolchain, or third-party runtime dependencies.
2. **Reproducible 3-Stage Self-Hosting:** Every release verifies `SHA256(Stage2) == SHA256(Stage3)` across supported host platforms.
3. **Safety Without Runtime Tax:** Mutable Value Semantics (`let`/`inout`/`sink`), algebraic effects (`ply`/`with` + `/ no_alloc`), and opt-in `@verify` proofs remain zero-GC and zero-hidden-allocation.
4. **Open, Predictable Evolution:** Breaking changes are gated behind opt-in editions with cross-edition interoperability and Apache-2.0 licensing.
