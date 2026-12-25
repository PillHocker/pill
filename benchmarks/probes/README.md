# Probe programs

Ordinary programs that the Pill compiler was **not** tuned on, each in Pill, C, Blood, Go, and Rust. They show how Pill does on general code it has no special optimization for — wins and losses alike.

This directory includes both the original 8 probes (`collatz`, `mandel`, `mix`, `nqueens`, `qsort`, `saxpy`, `sieve`, `structs`) and the 8 formerly held-out v0.3.0 validation programs (`base64`, `bintree`, `crc32`, `hashmap`, `matmul`, `nbody`, `strsearch`, `tokenize`), opened at release time.

`benchmarks/linux/run.ps1` builds and times them together with the main suite.

C is built with `-ffp-contract=off`, so that every program does the same arithmetic.
