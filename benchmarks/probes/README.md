# Probe programs

Ordinary programs that the Pill compiler was **not** tuned on, each in Pill and C. They show how Pill does on code it has no special optimization for. Today it loses to GCC and Clang on all of them.

`benchmarks/linux/run.ps1` builds and times them together with the main suite.

`mandel` currently gives a wrong answer in Pill, because float literals are parsed as 32-bit. CI lists it as a known failure and will complain once it is fixed, so that the exception gets removed.

C is built with `-ffp-contract=off`, so that every program does the same arithmetic.
