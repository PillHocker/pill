# Changelog

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Added

- Tail calls compile to loops, including `return x + f(...)`, so deep tail recursion no longer overflows the stack.
- Linux benchmarks against Blood, GCC, Clang and Go, and probe programs that the compiler was not tuned on.
- CI runs cross-compiled Linux binaries and compares their answers with GCC's.

### Changed

- Faster code: values that don't outlive a call use registers that need no saving, loops test their condition once per round, early returns skip the function setup, and `if c { n += 1 }` compiles without a jump.
- Byte-counting loops use AVX2 for all six comparisons, not only `==`.

### Fixed

- Constant folding of unsigned division, remainder, shifts and comparisons.
- `^=`, `|=`, `&=` and `%=` in the older `--ast` backend.
- `examples/basics.pill`, `std.core.io` and `std.alloc.vec` compile again.

### Known problems

- Float literals are parsed as 32-bit, so an `f64` such as `0.0075` loses precision.

## [0.2.0]

- Self-hosted compiler with an SSA intermediate representation, its own x86-64 backend, and Windows and Linux output.
