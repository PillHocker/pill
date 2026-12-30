#!/usr/bin/env python3
"""Differential fuzzer for Stage 2 Milestone 3B functions as values and closures.

Generates deterministic Pill programs covering bare fn refs, zero-alloc borrowing closures
(read + mutable captures inside pea fn), owning move/own fn closures returned from factories,
generic higher-order inference, aggregate structs, floats, and effectful fn(...) / Ops values.
Computes exact wrap-around i64 results in Python and compares Windows MIR, Windows --ast, and
Linux ELF64 (every 3rd case).
"""
import argparse
import os
import random
import shutil
import subprocess
import sys
import tempfile

MASK64 = (1 << 64) - 1


def i64(x: int) -> int:
    x &= MASK64
    return x - (1 << 64) if x >= (1 << 63) else x


def gen_case(rng: random.Random):
    a = rng.randint(-40, 40)
    b = rng.randint(-40, 40)
    c = rng.randint(-20, 20)
    k = rng.randint(1, 9)
    m = rng.randint(2, 7)
    d = rng.randint(1, 12)
    use_mul = rng.choice([True, False])
    use_eff_add = rng.choice([True, False])

    bare_v = i64(a * k + b)
    pea_v = i64((c + a) + (c + a + 3))
    mut_v = i64(b * 2 + d)
    own_v = i64((d * m) if use_mul else (d + m))
    gen_v = i64((a + b) * 3 - c)
    agg_v = i64((a + k) + (b * 2 - k))
    flt_v = int(float(m) * 2.5 + float(d))
    eff_base = i64(c + k) if use_eff_add else i64(c * k)
    eff_v = i64(eff_base + 5)
    total = i64(bare_v + pea_v + mut_v + own_v + gen_v + agg_v + flt_v + eff_v)
    want = total & 0x7F

    branch_flag = "true" if use_mul else "false"
    handler_name = "h_add" if use_eff_add else "h_mul"

    src = f"""
effect Ops {{
    fn op(x: i64, y: i64) -> i64
}}

struct Pair {{
    pub x: i64,
    pub y: i64,
}}

fn bare_calc(x: i64) -> i64 {{
    return x * {k} + ({b})
}}

fn h_add(x: i64, y: i64) -> i64 {{ return x + y }}
fn h_mul(x: i64, y: i64) -> i64 {{ return x * y }}

fn apply_gen[T, U](v: T, f: fn(T) -> U) -> U {{
    return f(v)
}}

fn apply_ops(x: i64, y: i64, f: fn(i64, i64) -> i64 / Ops) -> i64 / Ops {{
    return f(x, y)
}}

fn map_pair(p: Pair, f: fn(Pair) -> Pair) -> Pair {{
    return f(p)
}}

pea fn pea_calc(seed: i64, bias: i64) -> i64 {{
    let rd: fn(i64) -> i64 / no_alloc = |x| x + bias
    var acc: i64 = 0
    {{
        let add: fn(i64) / no_alloc = |v| {{ acc = acc + v }}
        add(rd(seed))
        add(rd(seed + 3))
    }}
    return acc
}}

fn make_op(flag: bool, factor: i64) -> own fn(i64) -> i64 {{
    if flag {{
        return move |x: i64| x * factor
    }} else {{
        return move |x: i64| x + factor
    }}
}}

fn main() -> i32 {{
    let bf: fn(i64) -> i64 = bare_calc
    let v_bare = bf({a})
    let v_pea = pea_calc({c}, {a})
    var acc: i64 = {b}
    {{
        let bump: fn(i64) = |n| {{ acc = acc * 2 + n }}
        bump({d})
    }}
    let v_mut = acc
    let owned = make_op({branch_flag}, {m})
    let v_own = owned({d})
    let c_cap: i64 = {c}
    let v_gen = apply_gen({a} + ({b}), |n| n * 3 - c_cap)
    let k_cap: i64 = {k}
    let p_out = map_pair(Pair {{ x: {a}, y: {b} }}, |p| Pair {{ x: p.x + k_cap, y: p.y * 2 - k_cap }})
    let v_agg = p_out.x + p_out.y
    let flt_fn: fn(f64) -> f64 = |x| x * 2.5 + {d}.0
    let v_flt = i64(flt_fn({m}.0))
    let ef: fn(i64, i64) -> i64 / Ops = |x, y| Ops.op(x, y) + 5
    let v_eff = ply Ops({handler_name}) {{
        apply_ops({c}, {k}, ef)
    }}
    let total = v_bare + v_pea + v_mut + v_own + v_gen + v_agg + v_flt + v_eff
    return i32(total & 127)
}}
"""
    return src, want


def run_linux_elf(elf_path: str) -> int:
    p_norm = os.path.abspath(elf_path).replace("\\", "/")
    wsl_p = subprocess.check_output(["wsl", "wslpath", "-a", p_norm]).decode("utf-8").strip()
    script = f'f=$(mktemp)\ncp \'{wsl_p}\' "$f"\nchmod +x "$f"\nset +e\n"$f"\nrc=$?\nrm -f "$f"\necho RC=$rc\n'
    out = subprocess.check_output(["wsl", "bash", "-s"], input=script.encode("utf-8")).decode("utf-8")
    for line in out.splitlines():
        if line.startswith("RC="):
            return int(line[3:])
    raise RuntimeError(f"missing RC in WSL output: {out!r}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--count", type=int, default=60)
    ap.add_argument("--seed", type=int, default=202606)
    ap.add_argument("--pillc", required=True)
    args = ap.parse_args()

    rng = random.Random(args.seed)
    has_wsl = shutil.which("wsl") is not None
    ok = 0
    for i in range(args.count):
        src, want = gen_case(rng)
        with tempfile.TemporaryDirectory() as td:
            src_p = os.path.join(td, "main.pill")
            with open(src_p, "w", encoding="utf-8") as f:
                f.write(src)
            win_bin = os.path.join(td, "win.exe")
            ast_bin = os.path.join(td, "ast.exe")
            subprocess.check_call([args.pillc, "build", src_p, "-o", win_bin])
            rc_win = subprocess.call([win_bin])
            if rc_win != want:
                print(f"FAIL case {i} WIN MIR: got {rc_win}, want {want}\n{src}")
                sys.exit(1)
            subprocess.check_call([args.pillc, "build", "--ast", src_p, "-o", ast_bin])
            rc_ast = subprocess.call([ast_bin])
            if rc_ast != want:
                print(f"FAIL case {i} WIN AST: got {rc_ast}, want {want}\n{src}")
                sys.exit(1)
            if has_wsl and (i % 3 == 0):
                elf_p = os.path.join(td, "prog.elf")
                subprocess.check_call([args.pillc, "build", "--target=linux", src_p, "-o", elf_p])
                rc_lin = run_linux_elf(elf_p)
                if rc_lin != want:
                    print(f"FAIL case {i} LINUX ELF: got {rc_lin}, want {want}\n{src}")
                    sys.exit(1)
            ok += 1
    print(f"OK: {ok}/{args.count}")


if __name__ == "__main__":
    main()
