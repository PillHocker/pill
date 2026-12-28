#!/usr/bin/env python3
"""Deterministic safety fuzzer & overhead harness for Pill Stage 1.

Uses only the Python 3 standard library. All generated sources and compiled
binaries live in a temporary directory and are deleted immediately on exit.
"""
import argparse
import os
import random
import statistics
import subprocess
import sys
import tempfile
import time
from pathlib import Path


def u64(x: int) -> int:
    return x & 0xFFFFFFFFFFFFFFFF


def i64(x: int) -> int:
    x &= 0xFFFFFFFFFFFFFFFF
    return x - 0x10000000000000000 if x & 0x8000000000000000 else x


def i32(x: int) -> int:
    x &= 0xFFFFFFFF
    return x - 0x100000000 if x & 0x80000000 else x


def gen_safe_fn(rng: random.Random, idx: int) -> tuple[str, int]:
    """Generate one safe Pill @noinline function using slices, Vec, HashMap, Arena, and @drop, plus its exact oracle."""
    kind = idx % 5
    if kind == 0:
        # Checked slice sum + subslice + arithmetic
        vals = [rng.randint(-100, 100) for _ in range(rng.randint(4, 12))]
        lo = rng.randint(0, len(vals) - 2)
        hi = rng.randint(lo + 1, len(vals))
        expected = i64(sum(vals[lo:hi]))
        lines = [
            "@noinline",
            f"fn safe_{idx}() -> i64 {{",
            "    var v = vec_i64_new(4)",
        ]
        for v in vals:
            lines.append(f"    vec_i64_push(inout v, {v})")
        lines += [
            "    let sl = vec_i64_as_slice(v)",
            f"    let sub = sl[{lo}..{hi}]",
            "    var acc: i64 = 0",
            "    var i: usize = 0",
            "    while i < sub.len {",
            "        acc += sub[i]",
            "        i += 1",
            "    }",
            "    return acc",
            "}",
        ]
        return "\n".join(lines), expected

    if kind == 1:
        # HashMap insert/update/remove + auto-drop
        keys = rng.sample(range(1, 200), rng.randint(4, 10))
        pairs = {k: rng.randint(-50, 50) for k in keys}
        rm = keys[0]
        upd = keys[1]
        upd_val = rng.randint(-50, 50)
        lines = [
            "@noinline",
            f"fn safe_{idx}() -> i64 {{",
            "    var m = map_i64_new(8)",
        ]
        for k, v in pairs.items():
            lines.append(f"    map_i64_set(inout m, {k}, {v})")
        lines.append(f"    map_i64_set(inout m, {upd}, {upd_val})")
        pairs[upd] = upd_val
        lines.append(f"    let _rm = map_i64_remove(inout m, {rm})")
        del pairs[rm]
        expected = i64(sum(pairs.values()) + len(pairs))
        lines.append("    var acc: i64 = i64(map_i64_len(m))")
        for k in pairs:
            lines.append(f"    acc += map_i64_get(m, {k}, 0)")
        lines += ["    return acc", "}"]
        return "\n".join(lines), expected

    if kind == 2:
        # Checked division / modulo with non-zero divisors + 32-bit wrap
        a = rng.randint(-50000, 50000)
        b = rng.choice([x for x in range(-17, 18) if x != 0])
        c = rng.randint(1, 1000)
        d = rng.randint(-1000, 1000)
        q = int(a / b)  # truncates toward zero, matching x86 IDIV
        r = a - q * b
        w = i32(c + d)
        expected = i64(q + r + w)
        lines = [
            "@noinline",
            f"fn safe_{idx}() -> i64 {{",
            f"    let a: i64 = {a}",
            f"    let b: i64 = {b}",
            f"    let c: i32 = {c}",
            f"    let d: i32 = {d}",
            "    return (a / b) + (a % b) + i64(c + d)",
            "}",
        ]
        return "\n".join(lines), expected

    if kind == 3:
        # Arena + generational HandlePool stale-handle rejection + auto-drop
        v1 = rng.randint(1, 500)
        v2 = rng.randint(1, 500)
        v3 = rng.randint(1, 500)
        expected = i64(v2 + v3)
        lines = [
            "@noinline",
            f"fn safe_{idx}() -> i64 {{",
            "    var a = arena_new(64)",
            "    let _p = arena_alloc_aligned(inout a, 16, 8)",
            "    var p = pool_i64_new(16)",
            f"    let h1 = pool_i64_insert(inout p, {v1})",
            f"    let h2 = pool_i64_insert(inout p, {v2})",
            "    let _r = pool_i64_remove(inout p, h1)",
            f"    let h3 = pool_i64_insert(inout p, {v3})",
            "    if pool_i64_is_valid(p, h1) { return -999999 }",
            "    return pool_i64_get(p, h2) + pool_i64_get(p, h3)",
            "}",
        ]
        return "\n".join(lines), expected

    # kind == 4: conditional move + loop break/continue + auto-drop of VecI64
    n = rng.randint(3, 10)
    cut = rng.randint(1, n)
    skip = rng.randint(0, max(0, cut - 1))
    do_move = rng.choice([True, False])
    acc = 0
    for i in range(n):
        if i == skip:
            continue
        if i == cut:
            break
        acc += i * 3 + 1
    expected = i64(acc + (7 if do_move else 11))
    lines = [
        "@noinline",
        f"fn safe_{idx}() -> i64 {{",
        "    var acc: i64 = 0",
        "    var i: i64 = 0",
        f"    while i < {n} {{",
        "        var tv = vec_i64_new(4)",
        "        vec_i64_push(inout tv, i * 3 + 1)",
        f"        if i == {skip} {{ i += 1; continue }}",
        f"        if i == {cut} {{ break }}",
        "        acc += vec_i64_get(tv, 0)",
        "        i += 1",
        "    }",
        "    var g = vec_i64_new(4)",
        f"    if {'true' if do_move else 'false'} {{",
        "        vec_i64_free(sink g)",
        "        return acc + 7",
        "    }",
        "    return acc + 11",
        "}",
    ]
    return "\n".join(lines), expected


def run_safe_fuzz(pillc: str, repo_root: Path, count: int, seed: int, linux: bool) -> None:
    rng = random.Random(seed)
    per_bin = 40
    batches = (count + per_bin - 1) // per_bin
    passed = 0
    with tempfile.TemporaryDirectory(prefix="pill_sfuzz_") as td:
        for b in range(batches):
            n_here = min(per_bin, count - passed)
            parts = [
                "import std.alloc.vec",
                "import std.alloc.hashmap",
                "import std.core.arena",
                "",
            ]
            checks = []
            for j in range(n_here):
                code, want = gen_safe_fn(rng, b * per_bin + j)
                parts.append(code)
                parts.append("")
                checks.append(f"    if safe_{b * per_bin + j}() != {want} {{ return {j + 1} }}")
            parts += ["fn main() -> i32 {"] + checks + ["    return 0", "}", ""]
            src = Path(td) / f"batch_{b}.pill"
            exe = Path(td) / (f"batch_{b}" if linux else f"batch_{b}.exe")
            src.write_text("\n".join(parts), encoding="utf-8")
            cmd = [pillc, "build", "--check-memory"]
            if linux:
                cmd += ["--target=linux"]
            cmd += [str(src), "-o", str(exe)]
            res = subprocess.run(cmd, cwd=repo_root, capture_output=True, text=True)
            if res.returncode != 0:
                raise RuntimeError(f"safe batch {b} failed to build:\n{res.stdout}\n{res.stderr}")
            if linux:
                wp = subprocess.run(["wsl", "wslpath", "-a", str(exe).replace("\\", "/")], capture_output=True, text=True, check=True).stdout.strip()
                sh = f"f=$(mktemp)\ncp '{wp}' \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\nexit $rc\n"
                run = subprocess.run(["wsl", "bash", "-s"], input=sh, capture_output=True, text=True)
            else:
                run = subprocess.run([str(exe)], capture_output=True, text=True)
            if run.returncode != 0:
                raise RuntimeError(f"safe batch {b} failed at runtime (rc={run.returncode}):\n{run.stderr}")
            src.unlink(missing_ok=True)
            exe.unlink(missing_ok=True)
            passed += n_here
    print(f"SAFE_FUZZ ({'linux' if linux else 'windows'}, --check-memory): {passed}/{count} passed, 0 faults")


def gen_attack(rng: random.Random, idx: int) -> tuple[str, str]:
    """Generate a single-rule-breaker program. Returns (source, mode='compile'|'runtime101')."""
    kind = idx % 13
    if kind == 0:
        # Slice OOB read
        n = rng.randint(1, 8)
        bad = rng.randint(n, n + 50)
        s = "A" * n
        return f'@noinline fn f(s: [u8], i: i64) -> u8 {{ return s[i] }}\nfn main() -> i32 {{ return i32(f("{s}", {bad})) }}\n', "runtime101"
    if kind == 1:
        # Vec OOB set
        n = rng.randint(1, 5)
        bad = rng.randint(n, n + 10)
        return f'import std.alloc.vec\nfn main() -> i32 {{ var v = vec_i64_new(4); vec_i64_push(inout v, 1); vec_i64_set(inout v, {bad}, 9); return 0 }}\n', "runtime101"
    if kind == 2:
        # Return pointer to local (direct / struct / make_slice)
        v = rng.randint(1, 100)
        sub = idx % 3
        if sub == 0:
            return f'fn bad() -> *i64 {{ let x: i64 = {v}; return &x }}\nfn main() -> i32 {{ let _ = bad(); return 0 }}\n', "compile"
        if sub == 1:
            return f'struct W {{ p: *i64 }}\nfn bad() -> W {{ let x: i64 = {v}; return W {{ p: &x }} }}\nfn main() -> i32 {{ let _ = bad(); return 0 }}\n', "compile"
        return f'fn bad() -> [i64] {{ let x: i64 = {v}; return unsafe {{ make_slice(&x, 1) }} }}\nfn main() -> i32 {{ let _ = bad(); return 0 }}\n', "compile"
    if kind == 3:
        # Use after free
        return 'import std.alloc.vec\nfn main() -> i32 { var v = vec_i64_new(4); vec_i64_free(sink v); return i32(vec_i64_get(v, 0)) }\n', "compile"
    if kind == 4:
        # Double free
        return 'import std.alloc.hashmap\nfn main() -> i32 { var m = map_i64_new(8); map_i64_free(sink m); map_i64_free(sink m); return 0 }\n', "compile"
    if kind == 5:
        # View invalidated by push
        return 'import std.alloc.vec\nfn main() -> i32 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); let s = vec_i64_as_slice(v); vec_i64_push(inout v, 2); return i32(s[0]) }\n', "compile"
    if kind == 6:
        # Return view of local owner
        return 'import std.alloc.vec\nfn bad() -> [i64] { var v = vec_i64_new(4); return vec_i64_as_slice(v) }\nfn main() -> i32 { let _ = bad(); return 0 }\n', "compile"
    if kind == 7:
        # Uninitialized local
        return 'fn main() -> i32 { var x: i64\n return i32(x) }\n', "compile"
    if kind == 8:
        # Mutate private container field
        return 'import std.alloc.vec\nfn main() -> i32 { var v = vec_i64_new(4); v.len = 999; return 0 }\n', "compile"
    if kind == 9:
        # Integer to raw pointer outside unsafe
        addr = rng.randint(1, 0xFFFF)
        return f'fn main() -> i32 {{ let p = {addr} as *i64; let _ = p; return 0 }}\n', "compile"
    if kind == 10:
        # Borrowed param move
        return 'import std.alloc.vec\nfn steal(v: let VecI64) { vec_i64_free(sink v) }\nfn main() -> i32 { return 0 }\n', "compile"
    if kind == 11:
        # Allocation size overflow
        return 'import std.alloc.hashmap\nfn main() -> i32 { var m = map_i64_new(0x4000000000000000); let _ = map_i64_len(m); return 0 }\n', "runtime101"
    # Div by zero
    return '@noinline fn d(a: i64, b: i64) -> i64 { return a / b }\nfn main() -> i32 { return i32(d(42, 0)) }\n', "runtime101"


def run_attack_fuzz(pillc: str, repo_root: Path, count: int, seed: int) -> None:
    rng = random.Random(seed + 1)
    escaped = 0
    compile_caught = 0
    runtime_caught = 0
    with tempfile.TemporaryDirectory(prefix="pill_afuzz_") as td:
        for i in range(count):
            src_txt, mode = gen_attack(rng, i)
            src = Path(td) / f"atk_{i}.pill"
            src.write_text(src_txt, encoding="utf-8")
            if mode == "compile":
                res = subprocess.run([pillc, "check", str(src)], cwd=repo_root, capture_output=True, text=True)
                if res.returncode != 0:
                    compile_caught += 1
                else:
                    escaped += 1
                    print(f"ESCAPED compile attack #{i}:\n{src_txt}")
            else:
                exe = Path(td) / f"atk_{i}.exe"
                bres = subprocess.run([pillc, "build", str(src), "-o", str(exe)], cwd=repo_root, capture_output=True, text=True)
                if bres.returncode != 0:
                    compile_caught += 1
                else:
                    rres = subprocess.run([str(exe)], capture_output=True, text=True)
                    exe.unlink(missing_ok=True)
                    if rres.returncode == 101:
                        runtime_caught += 1
                    else:
                        escaped += 1
                        print(f"ESCAPED runtime attack #{i} (rc={rres.returncode}):\n{src_txt}")
            src.unlink(missing_ok=True)
    print(f"ATTACK_FUZZ: compile_caught={compile_caught} runtime_caught={runtime_caught} escaped={escaped}/{count}")
    if escaped > 0:
        raise RuntimeError(f"{escaped} attacks escaped!")


def measure_cost(pillc: str, repo_root: Path) -> None:
    with tempfile.TemporaryDirectory(prefix="pill_scost_") as td:
        # 1. Hello world binary size & startup latency
        hello_src = Path(td) / "hello.pill"
        hello_exe = Path(td) / "hello.exe"
        hello_src.write_text('import std.core.io\nfn main() -> i32 { println("hi"); return 0 }\n', encoding="utf-8")
        subprocess.run([pillc, "build", str(hello_src), "-o", str(hello_exe)], cwd=repo_root, check=True)
        hello_sz = hello_exe.stat().st_size
        st_times = []
        for _ in range(15):
            t0 = time.perf_counter_ns()
            subprocess.run([str(hello_exe)], capture_output=True, check=True)
            st_times.append((time.perf_counter_ns() - t0) / 1e6)

        # 2. Slice bounds-check overhead: checked loop vs @no_bounds_check loop on 2M reads
        def bench_prog(unchecked: bool) -> list[float]:
            attr = "@no_bounds_check\n" if unchecked else ""
            call = "unsafe { sum_fn(sl, 2000000) }" if unchecked else "sum_fn(sl, 2000000)"
            src = Path(td) / ("ub.pill" if unchecked else "cb.pill")
            exe = Path(td) / ("ub.exe" if unchecked else "cb.exe")
            src.write_text(f"""import std.alloc.vec
{attr}@noinline
fn sum_fn(s: [i64], n: usize) -> i64 {{
    var acc: i64 = 0
    var r: usize = 0
    while r < 400 {{
        var i: usize = 0
        while i < n / 400 {{
            acc += s[i]
            i += 1
        }}
        r += 1
    }}
    return acc
}}
fn main() -> i32 {{
    var v = vec_i64_new(5000)
    var i: i64 = 0
    while i < 5000 {{
        vec_i64_push(inout v, i)
        i += 1
    }}
    let sl = vec_i64_as_slice(v)
    let total = {call}
    if total == 0 {{ return 1 }}
    return 0
}}
""", encoding="utf-8")
            subprocess.run([pillc, "build", str(src), "-o", str(exe)], cwd=repo_root, check=True)
            subprocess.run([str(exe)], check=True)  # warmup
            times = []
            for _ in range(15):
                t0 = time.perf_counter_ns()
                subprocess.run([str(exe)], check=True)
                times.append((time.perf_counter_ns() - t0) / 1e6)
            return times

        chk = bench_prog(False)
        unchk = bench_prog(True)
        chk_m = statistics.median(chk)
        unchk_m = statistics.median(unchk)
        pct = ((chk_m - unchk_m) / unchk_m * 100.0) if unchk_m > 0 else 0.0
        print(f"HELLO_SIZE_BYTES={hello_sz} STARTUP_MEDIAN_MS={statistics.median(st_times):.2f}")
        print(f"SLICE_SUM_CHECKED_MS={chk_m:.2f} UNCHECKED_MS={unchk_m:.2f} OVERHEAD_PCT={pct:+.2f}%")


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--pillc", required=True)
    ap.add_argument("--safe-count", type=int, default=10000)
    ap.add_argument("--linux-safe-count", type=int, default=400)
    ap.add_argument("--attack-count", type=int, default=500)
    ap.add_argument("--seed", type=int, default=20261227)
    ap.add_argument("--measure-cost", action="store_true")
    args = ap.parse_args()

    repo_root = Path(__file__).resolve().parents[2]
    if args.safe_count > 0:
        run_safe_fuzz(args.pillc, repo_root, args.safe_count, args.seed, False)
    if args.linux_safe_count > 0:
        run_safe_fuzz(args.pillc, repo_root, args.linux_safe_count, args.seed + 7, True)
    if args.attack_count > 0:
        run_attack_fuzz(args.pillc, repo_root, args.attack_count, args.seed)
    if args.measure_cost:
        measure_cost(args.pillc, repo_root)


if __name__ == "__main__":
    main()
