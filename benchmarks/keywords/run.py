"""Compare Pill's signature keywords (plow, ply, pea) against C, C++, Rust, and Go on Linux.

Usage (from WSL after cross-compiling benchmarks/keywords/*.pill to /tmp/kw_bench/*.pill):
    python3 benchmarks/keywords/run.py
"""
import os
import random
import statistics
import subprocess
import time
from pathlib import Path

D = Path("/tmp/kw_bench")
D.mkdir(parents=True, exist_ok=True)
ENV = os.environ.copy()
ENV["PATH"] = f"{Path.home()}/.cargo/bin:{Path.home()}/.blood/bin:" + ENV["PATH"]

PLOW_C = r"""
#include <stdint.h>
#include <stdlib.h>
__attribute__((noinline)) static void saxpy(double a, const double *restrict x, double *restrict y, size_t n) {
    for (size_t i = 0; i < n; i++) y[i] = a * x[i] + y[i];
}
int main(void) {
    size_t n = 65536;
    double *x = (double*)malloc(n * sizeof(double));
    double *y = (double*)malloc(n * sizeof(double));
    for (size_t i = 0; i < n; i++) { x[i] = (double)((i * 7 + 3) & 31) * 0.125; y[i] = 1.0; }
    for (int r = 0; r < 256; r++) saxpy(0.5, x, y, n);
    double s = 0.0;
    for (size_t i = 0; i < n; i++) s += y[i];
    return (int)((int64_t)s % 251);
}
"""

PLOW_RS = r"""
#[inline(never)]
fn saxpy(a: f64, x: &[f64], y: &mut [f64]) {
    for i in 0..y.len() { y[i] = a * x[i] + y[i]; }
}
fn main() {
    let n = 65536usize;
    let mut x = vec![0.0f64; n];
    let mut y = vec![1.0f64; n];
    for i in 0..n { x[i] = (((i * 7 + 3) & 31) as f64) * 0.125; }
    for _ in 0..256 { saxpy(0.5, &x, &mut y); }
    let mut s = 0.0f64;
    for i in 0..n { s += y[i]; }
    std::process::exit(((s as i64) % 251) as i32);
}
"""

PLOW_GO = r"""
package main
import "os"
//go:noinline
func saxpy(a float64, x, y []float64) {
    for i := 0; i < len(y); i++ { y[i] = a*x[i] + y[i] }
}
func main() {
    n := 65536
    x := make([]float64, n)
    y := make([]float64, n)
    for i := 0; i < n; i++ { x[i] = float64((i*7+3)&31) * 0.125; y[i] = 1.0 }
    for r := 0; r < 256; r++ { saxpy(0.5, x, y) }
    s := 0.0
    for i := 0; i < n; i++ { s += y[i] }
    os.Exit(int(int64(s) % 251))
}
"""

PLY_C = r"""
#include <stdint.h>
typedef struct { int64_t (*step)(int64_t, int64_t); } Ops;
__attribute__((noinline)) static int64_t add_step(int64_t acc, int64_t x) { return acc + x; }
__attribute__((noinline)) static int64_t xor_step(int64_t acc, int64_t x) { return acc ^ (x * 3 + 1); }
__attribute__((noinline)) static int64_t run_loop(const Ops *ops, int64_t n) {
    int64_t acc = 0;
    for (int64_t i = 0; i < n; i++) acc = ops->step(acc, i);
    return acc;
}
int main(void) {
    Ops o1 = { add_step };
    Ops o2 = { xor_step };
    int64_t a = run_loop(&o1, 10000000);
    int64_t b = run_loop(&o2, 10000000);
    int64_t r = (a ^ b) % 251;
    if (r < 0) r += 251;
    return (int)r;
}
"""

PLY_CPP = r"""
#include <stdint.h>
struct Stepper { virtual int64_t step(int64_t acc, int64_t x) const = 0; };
struct AddStep final : Stepper {
    __attribute__((noinline)) int64_t step(int64_t acc, int64_t x) const override { return acc + x; }
};
struct XorStep final : Stepper {
    __attribute__((noinline)) int64_t step(int64_t acc, int64_t x) const override { return acc ^ (x * 3 + 1); }
};
__attribute__((noinline)) static int64_t run_loop(const Stepper &s, int64_t n) {
    int64_t acc = 0;
    for (int64_t i = 0; i < n; i++) acc = s.step(acc, i);
    return acc;
}
int main() {
    AddStep o1; XorStep o2;
    int64_t a = run_loop(o1, 10000000);
    int64_t b = run_loop(o2, 10000000);
    int64_t r = (a ^ b) % 251;
    if (r < 0) r += 251;
    return (int)r;
}
"""

PLY_RS = r"""
trait Stepper { fn step(&self, acc: i64, x: i64) -> i64; }
struct AddStep;
struct XorStep;
impl Stepper for AddStep {
    #[inline(never)] fn step(&self, acc: i64, x: i64) -> i64 { acc.wrapping_add(x) }
}
impl Stepper for XorStep {
    #[inline(never)] fn step(&self, acc: i64, x: i64) -> i64 { acc ^ x.wrapping_mul(3).wrapping_add(1) }
}
#[inline(never)]
fn run_loop(s: &dyn Stepper, n: i64) -> i64 {
    let mut acc: i64 = 0;
    for i in 0..n { acc = s.step(acc, i); }
    acc
}
fn main() {
    let a = run_loop(&AddStep, 10_000_000);
    let b = run_loop(&XorStep, 10_000_000);
    let mut r = (a ^ b) % 251;
    if r < 0 { r += 251; }
    std::process::exit(r as i32);
}
"""

PLY_GO = r"""
package main
import "os"
type Stepper interface { Step(acc, x int64) int64 }
type AddStep struct{}
type XorStep struct{}
//go:noinline
func (AddStep) Step(acc, x int64) int64 { return acc + x }
//go:noinline
func (XorStep) Step(acc, x int64) int64 { return acc ^ (x*3 + 1) }
//go:noinline
func runLoop(s Stepper, n int64) int64 {
    var acc int64 = 0
    for i := int64(0); i < n; i++ { acc = s.Step(acc, i) }
    return acc
}
func main() {
    a := runLoop(AddStep{}, 10000000)
    b := runLoop(XorStep{}, 10000000)
    r := (a ^ b) % 251
    if r < 0 { r += 251 }
    os.Exit(int(r))
}
"""

PEA_C = r"""
#include <stdint.h>
static inline uint64_t rotl64(uint64_t v, unsigned n) { return (v << n) | (v >> (64 - n)); }
__attribute__((noinline)) static uint64_t mix_rounds(uint64_t n) {
    uint64_t a = 0x123456789abcdef0ULL, b = 0xfedcba9876543210ULL;
    for (uint64_t i = 0; i < n; i++) {
        a = a + b + i;
        b = rotl64(b ^ a, 13);
        a = a + b;
        b = rotl64(b ^ a, 31);
    }
    return a ^ b;
}
int main(void) { return (int)(mix_rounds(20000000) % 251); }
"""

PEA_RS = r"""
#[inline(never)]
fn mix_rounds(n: u64) -> u64 {
    let mut a: u64 = 0x123456789abcdef0;
    let mut b: u64 = 0xfedcba9876543210;
    for i in 0..n {
        a = a.wrapping_add(b).wrapping_add(i);
        b = (b ^ a).rotate_left(13);
        a = a.wrapping_add(b);
        b = (b ^ a).rotate_left(31);
    }
    a ^ b
}
fn main() { std::process::exit((mix_rounds(20_000_000) % 251) as i32); }
"""

PEA_GO = r"""
package main
import ("math/bits"; "os")
//go:noinline
func mixRounds(n uint64) uint64 {
    a := uint64(0x123456789abcdef0)
    b := uint64(0xfedcba9876543210)
    for i := uint64(0); i < n; i++ {
        a = a + b + i
        b = bits.RotateLeft64(b^a, 13)
        a = a + b
        b = bits.RotateLeft64(b^a, 31)
    }
    return a ^ b
}
func main() { os.Exit(int(mixRounds(20000000) % 251)) }
"""

SOURCES = {
    "plow_saxpy": {"c": PLOW_C, "cpp": PLOW_C, "rs": PLOW_RS, "go": PLOW_GO},
    "ply_dispatch": {"c": PLY_C, "cpp": PLY_CPP, "rs": PLY_RS, "go": PLY_GO},
    "pea_kernel": {"c": PEA_C, "cpp": PEA_C, "rs": PEA_RS, "go": PEA_GO},
}


def run_cmd(cmd):
    subprocess.run(cmd, env=ENV, check=True)


def main():
    for name, srcs in SOURCES.items():
        (D / f"{name}.c").write_text(srcs["c"])
        (D / f"{name}.cpp").write_text(srcs["cpp"])
        (D / f"{name}.rs").write_text(srcs["rs"])
        (D / f"{name}.go").write_text(srcs["go"])
        run_cmd(["gcc", "-O3", "-march=native", "-ffp-contract=off", str(D / f"{name}.c"), "-o", str(D / f"{name}.gcc")])
        run_cmd(["clang", "-O3", "-march=native", "-ffp-contract=off", str(D / f"{name}.c"), "-o", str(D / f"{name}.clang")])
        run_cmd(["g++", "-O3", "-march=native", "-ffp-contract=off", "-Drestrict=__restrict__", str(D / f"{name}.cpp"), "-o", str(D / f"{name}.cpp_bin")])
        run_cmd(["rustc", "-C", "opt-level=3", "-C", "target-cpu=native", str(D / f"{name}.rs"), "-o", str(D / f"{name}.rust")])
        run_cmd(["go", "build", "-o", str(D / f"{name}.go_bin"), str(D / f"{name}.go")])
        os.chmod(D / f"{name}.pill", 0o755)

    langs = [("pill", "Pill"), ("gcc", "C (GCC)"), ("clang", "C (Clang)"), ("cpp_bin", "C++ (G++)"), ("rust", "Rust"), ("go_bin", "Go")]
    runs = 15

    print(f"{'benchmark':15s}" + "".join(f"{label:>12s}" for _, label in langs))
    for name in SOURCES:
        times = {k: [] for k, _ in langs}
        exits = {}
        jobs = [(k, str(D / f"{name}.{k}")) for k, _ in langs]
        for r in range(runs + 1):
            random.shuffle(jobs)
            for k, exe in jobs:
                t0 = time.perf_counter()
                pid = os.posix_spawn(exe, [exe], os.environ)
                _, st = os.waitpid(pid, 0)
                dt = (time.perf_counter() - t0) * 1e3
                rc = os.waitstatus_to_exitcode(st)
                if exits.setdefault(name, rc) != rc:
                    raise SystemExit(f"MISMATCH on {name}: {k} exited {rc}, expected {exits[name]}")
                if r > 0:
                    times[k].append(dt)
        row = f"{name:15s}" + "".join(f"{statistics.median(times[k]):9.2f} ms" for k, _ in langs)
        print(row + f"   (exit={exits[name]})")


if __name__ == "__main__":
    main()
