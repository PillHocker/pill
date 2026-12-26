# Pill RFC Process

Language, compiler, standard library, and ABI changes follow a lightweight RFC workflow:

1. **Proposal:** Open a short RFC document describing the motivation, syntax/semantics, `/ no_alloc` and MVS impact, and zero-dependency implementation plan.
2. **Prototype & Benchmarks:** Validate the change against the 3-stage self-hosting fixpoint (`SHA256(Stage2) == SHA256(Stage3)`), conformance tests, and benchmark suite.
3. **Final Comment Period:** Core maintainers review compatibility with frozen editions and C ABI guarantees before merging.
4. **Editions:** Breaking syntax or ergonomic improvements are opt-in via `edition` in `pill.toml` so packages across editions compile together cleanly.
