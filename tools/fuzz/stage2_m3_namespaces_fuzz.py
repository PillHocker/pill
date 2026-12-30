#!/usr/bin/env python3
"""Differential fuzzer for Stage 2 Milestone 3 namespaces, colliding names, and imports.

Generates deterministic 3-module Pill programs with colliding names (Item, Kind, LIMIT,
compute, private helper, methods) plus diamond imports, computes exact wrap-around expected
results in Python, and compares Windows MIR, Windows --ast, and Linux ELF64 (every 3rd case).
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
    la = rng.randint(1, 50)
    lb = rng.randint(1, 50)
    lc = rng.randint(1, 50)
    base = rng.randint(1, 100)
    a_mul = rng.randint(1, 9)
    b_mul = rng.randint(1, 9)
    c_mul = rng.randint(1, 9)
    x1 = rng.randint(-20, 40)
    x2 = rng.randint(-20, 40)
    x3 = rng.randint(-20, 40)
    use_alias = rng.choice([True, False])
    use_glob_c = rng.choice([True, False])
    use_sel_alias = rng.choice([True, False])

    # Oracle
    common_mix = lambda x: i64(x * 2 + base)
    a_helper = lambda x: i64(i64(x * a_mul) + la)
    b_helper = lambda x: i64(i64(x * b_mul) + lb)
    a_score = lambda tag, h: i64(i64(tag + h) + la)
    b_score = lambda tag, h: i64(i64(tag * 3 - h) + lb)
    a_compute = lambda x: i64(a_helper(x) + a_score(x, la))
    b_compute = lambda x: i64(b_helper(x) + b_score(x, lb))
    c_fn = lambda x: i64(i64(x * c_mul) + lc)
    left_v = i64(common_mix(x1) + a_compute(x1))
    right_v = i64(common_mix(x2) + b_compute(x2))
    cv = c_fn(x3)
    kv = i64(x1 + 10) if (x1 & 1) == 0 else i64(x2 + 20)
    total = i64(i64(i64(left_v + right_v) + cv) + kv)
    want_exit = total & 0x7F

    b_imp = "import mod_b as mb" if use_alias else "import mod_b"
    b_ref = "mb" if use_alias else "mod_b"
    if use_glob_c:
        c_imp = "import mod_c { * }"
        c_call = f"c_calc({x3})"
        c_lim = "C_LIMIT"
    elif use_sel_alias:
        c_imp = "import mod_c { c_calc as cc, C_LIMIT as CL }"
        c_call = f"cc({x3})"
        c_lim = "CL"
    else:
        c_imp = "import mod_c { c_calc, C_LIMIT }"
        c_call = f"c_calc({x3})"
        c_lim = "C_LIMIT"

    files = {
        "common.pill": f"""
pub const BASE: i64 = {base}
pub fn mix(x: i64) -> i64 {{
    return x * 2 + BASE
}}
""",
        "mod_a.pill": f"""
import common
pub const LIMIT: i64 = {la}
fn helper(x: i64) -> i64 {{ return x * {a_mul} + LIMIT }}
pub struct Item {{
    pub tag: i64,
    priv_h: i64,
}}
impl Item {{
    pub fn new(t: i64, h: i64) -> Self {{ return Self {{ tag: t, priv_h: h }} }}
    fn bonus(self) -> i64 {{ return self.priv_h + LIMIT }}
    pub fn score(self) -> i64 {{ return self.tag + self.bonus() }}
}}
pub enum Kind {{
    Empty,
    Val(i64),
}}
pub fn compute(x: i64) -> i64 {{
    let it = Item.new(x, LIMIT)
    return helper(x) + it.score()
}}
pub fn left_val(x: i64) -> i64 {{
    return common.mix(x) + compute(x)
}}
""",
        "mod_b.pill": f"""
import common as cm
pub const LIMIT: i64 = {lb}
fn helper(x: i64) -> i64 {{ return x * {b_mul} + LIMIT }}
pub struct Item {{
    pub tag: i64,
    priv_h: i64,
}}
impl Item {{
    pub fn new(t: i64, h: i64) -> Self {{ return Self {{ tag: t, priv_h: h }} }}
    fn bonus(self) -> i64 {{ return LIMIT - self.priv_h }}
    pub fn score(self) -> i64 {{ return self.tag * 3 + self.bonus() }}
}}
pub enum Kind {{
    Empty,
    Val(i64),
}}
pub fn compute(x: i64) -> i64 {{
    let it = Item.new(x, LIMIT)
    return helper(x) + it.score()
}}
pub fn right_val(x: i64) -> i64 {{
    return cm.mix(x) + compute(x)
}}
""",
        "mod_c.pill": f"""
pub const C_LIMIT: i64 = {lc}
pub fn c_calc(x: i64) -> i64 {{ return x * {c_mul} + C_LIMIT }}
""",
        "main.pill": f"""
import mod_a
{b_imp}
{c_imp}

fn main() -> i32 {{
    let lv = mod_a.left_val({x1})
    let rv = {b_ref}.right_val({x2})
    if {c_lim} != {lc} {{ return 121 }}
    if mod_a.LIMIT != {la} or {b_ref}.LIMIT != {lb} {{ return 122 }}
    let cv = {c_call}
    let ka = mod_a.Kind.Val({x1} + 10)
    let kb = {b_ref}.Kind.Val({x2} + 20)
    let kv = if ({x1} & 1) == 0 {{
        match ka {{
            mod_a.Kind.Empty => 0,
            mod_a.Kind.Val(v) => v,
        }}
    }} else {{
        match kb {{
            {b_ref}.Kind.Empty => 0,
            {b_ref}.Kind.Val(v) => v,
        }}
    }}
    let total = lv + rv + cv + kv
    return i32(total & 127)
}}
""",
    }
    return files, want_exit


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
    ap.add_argument("--seed", type=int, default=202604)
    ap.add_argument("--pillc", required=True)
    args = ap.parse_args()

    rng = random.Random(args.seed)
    has_wsl = shutil.which("wsl") is not None
    ok = 0
    for i in range(args.count):
        files, want = gen_case(rng)
        with tempfile.TemporaryDirectory() as td:
            for name, content in files.items():
                with open(os.path.join(td, name), "w", encoding="utf-8") as f:
                    f.write(content)
            main_p = os.path.join(td, "main.pill")
            win_bin = os.path.join(td, "win.exe")
            ast_bin = os.path.join(td, "ast.exe")
            subprocess.check_call([args.pillc, "build", main_p, "-o", win_bin])
            rc_win = subprocess.call([win_bin])
            if rc_win != want:
                print(f"FAIL case {i} WIN MIR: got {rc_win}, want {want}")
                sys.exit(1)
            subprocess.check_call([args.pillc, "build", "--ast", main_p, "-o", ast_bin])
            rc_ast = subprocess.call([ast_bin])
            if rc_ast != want:
                print(f"FAIL case {i} WIN AST: got {rc_ast}, want {want}")
                sys.exit(1)
            if has_wsl and (i % 3 == 0):
                elf_bin = os.path.join(td, "lin.elf")
                subprocess.check_call([args.pillc, "build", "--target=linux", main_p, "-o", elf_bin])
                rc_lin = run_linux_elf(elf_bin)
                if rc_lin != want:
                    print(f"FAIL case {i} LINUX ELF: got {rc_lin}, want {want}")
                    sys.exit(1)
            ok += 1
    print(f"OK: {ok}/{args.count}")


if __name__ == "__main__":
    main()
