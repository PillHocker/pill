#!/usr/bin/env python3
"""Differential fuzzer for Stage 2 Milestone 3C iteration, f-strings, and user operators.

Generates deterministic Pill programs combining custom Iter/IntoIter in `for`, zero-alloc
`f"..."` formatting (`fmt_write` + standalone `f"..."` + `:x` + `:X` + `:.2`), and user
operators (`==`, `!=`, `<`, `<=`, `>`, `>=`, `[]`, `[]=`, `[]+=`). Computes exact wrap-around
i64 answers in Python and compares Windows MIR, Windows --ast, and Linux ELF64 (every 3rd).
"""
import argparse
import os
import pathlib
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
    lo = rng.randint(-10, 10)
    span = rng.randint(2, 9)
    hi = lo + span
    step = rng.randint(1, 3)
    x1 = rng.randint(-30, 30)
    y1 = rng.randint(-30, 30)
    x2 = rng.randint(-30, 30)
    y2 = rng.randint(-30, 30)
    b0 = rng.randint(-20, 20)
    b1 = rng.randint(-20, 20)
    b2 = rng.randint(-20, 20)
    b3 = rng.randint(-20, 20)
    idx_set = rng.randint(0, 3)
    add_v = rng.randint(-15, 15)
    hx = rng.randint(0, 4095)
    flt_whole = rng.randint(1, 20)
    flt_q = rng.choice([0, 25, 50, 75])
    flt_str = f"{flt_whole}.{flt_q:02d}"

    it_sum = 0
    cur = lo
    while cur < hi:
        it_sum = i64(it_sum + cur)
        cur += step

    eq_bit = 1 if (x1 == x2 and y1 == y2) else 0
    lt_bit = 1 if (x1 < x2 or (x1 == x2 and y1 < y2)) else 0
    gt_bit = 1 if (x1 > x2 or (x1 == x2 and y1 > y2)) else 0

    arr = [b0, b1, b2, b3]
    arr[idx_set] = i64(add_v)
    idx_add = (idx_set + 1) % 4
    arr[idx_add] = i64(arr[idx_add] + add_v)
    bag_sum = i64(arr[0] + arr[1] + arr[2] + arr[3])

    expected_f = f"v={add_v},hx={hx:x}/{hx:X},r={flt_str}"
    expected_p = f"P {{ x: {x1}, y: {y1} }}"
    expected_s = f"{{{expected_p}:{expected_f}}}"

    total = i64(it_sum + eq_bit * 3 + lt_bit * 5 + gt_bit * 7 + bag_sum + len(expected_f) + len(expected_s))
    want = total & 0x7F

    src = f"""
import std.core.fmt {{ * }}

struct StepIter {{
    pub cur: i64,
    pub end: i64,
    pub step: i64,
}}

impl Iter for StepIter {{
    fn next(inout self) -> Option[i64] {{
        if self.cur < self.end {{
            let v = self.cur
            self.cur = self.cur + self.step
            return Some(v)
        }}
        return None
    }}
}}

struct StepRange {{
    pub lo: i64,
    pub hi: i64,
    pub step: i64,
}}

impl IntoIter for StepRange {{
    fn iter(self) -> StepIter {{
        return StepIter {{ cur: self.lo, end: self.hi, step: self.step }}
    }}
}}

struct Vec4 {{
    pub data: [i64; 4],
}}

impl Index for Vec4 {{
    fn index(self, i: usize) -> i64 {{ return self.data[i] }}
}}

impl IndexMut for Vec4 {{
    fn index_set(inout self, i: usize, v: i64) {{ self.data[i] = v }}
}}

@derive(Eq, Ord, Show)
struct P {{
    pub x: i64,
    pub y: i64,
}}

pea fn write_tag(v: i64, hx: u32, r: f64, out: inout FmtBuf) {{
    fmt_write(inout out, f"v={{v}},hx={{hx:x}}/{{hx:X}},r={{r:.2}}")
}}

fn main() -> i32 {{
    let rg = StepRange {{ lo: {lo}, hi: {hi}, step: {step} }}
    var it_sum: i64 = 0
    for x in rg {{ it_sum += x }}

    let p1 = P {{ x: {x1}, y: {y1} }}
    let p2 = P {{ x: {x2}, y: {y2} }}
    var cmp_v: i64 = 0
    if p1 == p2 {{ cmp_v += 3 }}
    if p1 < p2 {{ cmp_v += 5 }}
    if p1 > p2 {{ cmp_v += 7 }}

    var bag = Vec4 {{ data: [{b0}, {b1}, {b2}, {b3}] }}
    bag[{idx_set}] = {add_v}
    bag[{idx_add}] += {add_v}
    let bag_sum = bag[0] + bag[1] + bag[2] + bag[3]

    var raw: [u8; 128] = [0; 128]
    var flen: i64 = 0
    var slen: i64 = 0
    unsafe {{
        var fb = fmt_from_raw(&raw[0], 128)
        write_tag({add_v}, {hx}, {flt_str}, inout fb)
        let fv = fmt_slice(fb)
        if fv != "{expected_f}" {{ return 121 }}
        flen = i64(fv.len)
        let st = f"{{{{{{p1}}:{{fv}}}}}}"
        if st != "{expected_s}" {{ return 122 }}
        slen = i64(st.len)
    }}
    let total = it_sum + cmp_v + bag_sum + flen + slen
    return i32(total & 127)
}}
"""
    return src, want


def run_linux_elf(elf_path: str) -> int:
    p_res = str(pathlib.Path(elf_path).resolve())
    wsl_p = "/mnt/" + p_res[0].lower() + p_res[2:].replace("\\", "/")
    script = f'f=$(mktemp)\ncp "{wsl_p}" "$f"\nchmod +x "$f"\nset +e\n"$f"\nrc=$?\nrm -f "$f"\necho RC=$rc\n'
    out = subprocess.check_output(["wsl", "bash", "-s"], input=script.encode("utf-8")).decode("utf-8")
    for line in out.splitlines():
        if line.startswith("RC="):
            return int(line[3:])
    raise RuntimeError(f"missing RC in WSL output: {out!r}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--count", type=int, default=60)
    ap.add_argument("--seed", type=int, default=202607)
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
