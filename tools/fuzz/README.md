# Pill Random-Program Fuzzer (`tools/fuzz/`)

Generates random Pill programs with exact Python reference answers, compiles them with both backends (MIR default and `--ast`), runs them on Windows and (optionally) Linux via WSL, and automatically shrinks any failing program to a minimal reproducer.

## Usage

```powershell
# Run 1,000 float and struct programs on Windows and Linux (Stage 0 exit gate)
python tools/fuzz/fuzz.py --pillc ./pillc.exe --suite float,struct --count 500 --linux

# Run all suites (int, float, struct, array), 300 each, on Windows and Linux
python tools/fuzz/fuzz.py --pillc ./pillc.exe --suite all --count 300 --linux

# Test every array length 0..130 explicitly
python tools/fuzz/fuzz.py --pillc ./pillc.exe --suite array --count 131 --linux
```

## Suites

- `int`: 64-bit/32-bit wrapping integer arithmetic, branches, nested `while` loops, `break`/`continue`, recursion/tail recursion, and byte-counting loops.
- `float`: IEEE-754 `f64` and `f32` `+ - * /`, unary `-`, comparisons, int/float and `f32`/`f64` casts, `NaN`, `+Inf`, `-Inf`, and `-0.0` (including sign-bit checks).
- `struct`: flat and nested structs passed by value, returned by value, copied, and mutated through `inout` parameters.
- `array`: pointer-backed arrays (`*mut u8`, `*mut i32`, `*mut i64`, `*mut f64`) covering every length from `0` to `130`.

## Floating-Point Semantics Decision (No Default FMA Contraction)

Pill does **not** fuse `a * b + c` into a single FMA instruction by default. Automatic FMA contraction changes floating-point rounding and breaks bit-exact reproducibility across targets and languages (for example, GCC and Clang with `-march=native` return `73` on `benchmarks/probes/mandel.c`, whereas strict IEEE-754 arithmetic gives `162`).

- All C benchmarks in this repository are compiled with `-ffp-contract=off` so every language performs the same IEEE-754 arithmetic.
- Fused multiply-add is offered only through explicit functions/intrinsics (such as `avx2_fma_f32x8`), never silently inserted by the optimizer.
