# Contributing to Pill

## Setup

You need Windows x64 and [Go](https://go.dev/dl/) 1.22 or newer. Go only builds the first stage; the compiler itself is written in Pill.

```powershell
.github/scripts/bootstrap.ps1 -Out pillc.exe
./pillc.exe run examples/hello.pill
```

The script builds the compiler three times and checks that stages 2 and 3 are identical.

WSL with Ubuntu is optional. Some tests use it to run Linux binaries, and the benchmarks need it.

## Where things are

| Path | What it is |
|---|---|
| `compiler/` | The compiler, written in Pill |
| `bootstrap/` | The Go compiler that builds stage 1, and the test suite |
| `stdlib/` | Standard library |
| `benchmarks/` | Benchmarks, their results and the script that draws the README images |
| `editors/` | VS Code extension and tree-sitter grammar |

`compiler/` may only use language features that `bootstrap/` supports, because the Go compiler has to build it.

## Before you open a pull request

```powershell
cd bootstrap
gofmt -l .
go vet ./...
go test -count=1 ./...
```

From the root of the repository:

```powershell
python .github/scripts/check_repo.py
```

CI runs the same checks. It also runs the cross-compiled Linux binaries and compares their answers with GCC's.

## Changing the optimizer or a backend

1. **A wrong answer is worse than a slow one.** Add a test that would fail if the optimization were wrong, including the edge cases: zero, negative numbers, type limits, empty and very short loops.
2. **Don't write an optimization for one benchmark.** Try an altered version of the program. If a small change loses the speedup, the optimization is too narrow.
3. **Show numbers** from before and after, and mention anything that got slower.
4. **Keep the compiler fast.** It should build itself in well under half a second.

## Updating the benchmark images

```powershell
benchmarks/linux/run.ps1 -UpdateHtml
benchmarks/run.ps1 -Json
python benchmarks/render_charts.py
```

The first command needs WSL with GCC, Clang, Go, Python 3 and Blood. The second needs Rust. Close other programs while they run.

## License

Contributions are licensed under [Apache-2.0](LICENSE), like the rest of the project.
