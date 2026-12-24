# Security policy

## Reporting a problem

Please don't open a public issue. Use **Report a vulnerability** on the repository's [Security tab](https://github.com/PillHocker/pill/security), which reaches the maintainers privately.

Include the smallest program or input that shows the problem, the command you ran and the output of `pillc version`.

## What counts

- A program that passes `pillc check`, uses no raw pointers or `extern` functions, and still corrupts memory
- Source code that makes the compiler itself corrupt memory or run code while compiling
- A release file that differs from what its source builds

Wrong answers and crashes without a security effect are ordinary bugs; a public issue is fine for those.

## Supported versions

Pill is before 1.0. Only the latest release and `main` get fixes. Don't use it yet where a compiler bug would be dangerous.
