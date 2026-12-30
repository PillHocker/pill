#!/usr/bin/env python3
"""Differential fuzzer for Stage 2 Milestone 3A traits, @derive, UFCS, and generic call inference.

Generates deterministic Pill programs with @derive(Eq, Ord, Hash, Clone), user traits with
default/overridden methods, UFCS disambiguation, generic trait impls, and inferred generic calls,
computes exact wrap-around i64 results in Python, and compares Windows MIR, Windows --ast, and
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
    x1 = rng.randint(-50, 50)
    y1 = rng.randint(-50, 50)
    x2 = rng.randint(-50, 50)
    y2 = rng.randint(-50, 50)
    a = rng.randint(-100, 100)
    b = rng.randint(-100, 100)
    k = rng.randint(1, 9)
    bias = rng.randint(-15, 15)
    override_def = rng.choice([True, False])

    base1 = i64(x1 + y1)
    ext1 = i64(base1 * 2 + bias) if override_def else i64(base1 * k)
    tag_a = i64(x1 * 3 + y1)
    tag_b = i64(y1 * 5 - x1)
    eq_bit = 1 if (x1 == x2 and y1 == y2) else 0
    cmp_v = 0
    if x1 < x2 or (x1 == x2 and y1 < y2):
        cmp_v = -1
    elif x1 > x2 or (x1 == x2 and y1 > y2):
        cmp_v = 1
    m_val = a if a >= b else b
    box_score = i64(7 if eq_bit == 1 else 3)
    unbox_v = i64(m_val + bias)
    total = i64(ext1 + tag_a + tag_b + eq_bit + cmp_v + m_val + box_score + unbox_v)
    want = total & 0x7F

    override_impl = (
        f"fn ext(self) -> i64 {{ return self.score() * 2 + ({bias}) }}"
        if override_def
        else ""
    )

    src = f"""
trait Scorer {{
    fn score(self) -> i64
    fn ext(self) -> i64 {{
        return self.score() * {k}
    }}
}}

trait TagA {{ fn tag(self) -> i64 }}
trait TagB {{ fn tag(self) -> i64 }}

@derive(Eq, Ord, Hash, Clone)
struct Pt {{
    pub x: i64,
    pub y: i64,
}}

impl Scorer for Pt {{
    fn score(self) -> i64 {{ return self.x + self.y }}
    {override_impl}
}}

impl TagA for Pt {{
    fn tag(self) -> i64 {{ return self.x * 3 + self.y }}
}}

impl TagB for Pt {{
    fn tag(self) -> i64 {{ return self.y * 5 - self.x }}
}}

struct Wrap[T] {{
    pub a: T,
    pub b: T,
}}

impl[T: Eq] Scorer for Wrap[T] {{
    fn score(self) -> i64 {{
        if self.a.eq(self.b) {{ return 7 }}
        return 3
    }}
}}

fn pick_max[T: Ord](x: T, y: T) -> T {{
    if x.cmp(y) >= 0 {{ return x }}
    return y
}}

fn first_of[T](w: Wrap[T]) -> T {{
    return w.a
}}

fn main() -> i32 {{
    let p1 = Pt {{ x: {x1}, y: {y1} }}
    let p1c = p1.clone()
    let p2 = Pt {{ x: {x2}, y: {y2} }}
    if not p1.eq(p1c) or p1.hash() != p1c.hash() {{ return 121 }}
    let eq_bit: i64 = if p1.eq(p2) {{ 1 }} else {{ 0 }}
    let cv: i64 = i64(p1.cmp(p2))
    let m = pick_max({a}, {b})
    let wp = Wrap[Pt] {{ a: p1, b: p2 }}
    let ws = wp.score()
    let uv = first_of(Wrap[i64] {{ a: m + ({bias}), b: 0 }})
    let total = p1.ext() + TagA.tag(p1) + TagB.tag(p1) + eq_bit + cv + m + ws + uv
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
    ap.add_argument("--seed", type=int, default=202605)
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
