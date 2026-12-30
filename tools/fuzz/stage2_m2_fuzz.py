#!/usr/bin/env python3
"""Deterministic differential fuzzer for Stage 2 Milestone 2: Methods (impl).

Generates random programs with structs, enums, concrete & generic impl blocks,
let/inout/sink receivers, Self, chained calls, and arrays of structs, then checks
that Windows MIR, Windows --ast, and Linux ELF64 (when WSL is available) all match
an exact Python oracle (wrapping 64-bit arithmetic).
"""
import argparse
import os
import random
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

MASK64 = (1 << 64) - 1


def i64(x: int) -> int:
    x &= MASK64
    return x - (1 << 64) if x & (1 << 63) else x


def has_wsl() -> bool:
    try:
        r = subprocess.run(["wsl.exe", "true"], capture_output=True, timeout=5)
        return r.returncode == 0
    except Exception:
        return False


def win_to_wsl(p: str) -> str:
    p_norm = os.path.abspath(p).replace("\\", "/")
    r = subprocess.run(["wsl", "wslpath", "-a", p_norm], capture_output=True, text=True, check=True)
    return r.stdout.strip()


def gen_program(rng: random.Random, idx: int):
    a0 = rng.randint(-50, 50)
    b0 = rng.randint(-50, 50)
    dx = rng.randint(-20, 20)
    dy = rng.randint(-20, 20)
    k = rng.randint(2, 9)
    tag_v = rng.randint(1, 30)
    use_enum_just = rng.choice([True, False])
    ev = rng.randint(0, 40)
    fb = rng.randint(0, 40)
    p0x, p0y = rng.randint(-10, 10), rng.randint(-10, 10)
    p1x, p1y = rng.randint(-10, 10), rng.randint(-10, 10)
    sw_a = rng.randint(0, 30)
    sw_b = rng.randint(0, 30)

    # Oracle
    x, y = i64(a0), i64(b0)
    x = i64(x + dx)
    y = i64(y + dy)
    s1 = i64(x * k + y)
    # chained: Pair.new(a0, b0).shifted(dx, dy).score(k)
    cx, cy = i64(a0 + dx), i64(b0 + dy)
    s2 = i64(cx * k + cy)
    # array of structs
    arr_sum = i64(i64(p0x * k + p0y) + i64(p1x * k + p1y))
    # generic box + specialized i64 method
    box_i = i64(tag_v * 2)
    box_v = i64(i64(a0 * k + b0) + 10)
    # generic enum
    m_val = i64(ev) if use_enum_just else i64(fb)
    # swapped pair
    sw_val = i64(sw_a + sw_b * 3)
    total = i64(s1 + s2 + arr_sum + box_i + box_v + m_val + sw_val)
    expected = total & 0x7F

    m_ctor = f"Maybe[i64].Just({ev})" if use_enum_just else "Maybe[i64].Nothing"
    src = f"""// fuzz case {idx}
struct Vec2 {{
    x: i64,
    y: i64,
}}

impl Vec2 {{
    fn new(x: i64, y: i64) -> Self {{
        return Self {{ x: x, y: y }}
    }}
    fn shifted(self, dx: i64, dy: i64) -> Self {{
        return Self {{ x: self.x + dx, y: self.y + dy }}
    }}
    fn move_by(inout self, dx: i64, dy: i64) {{
        self.x += dx
        self.y += dy
    }}
    fn score(self: let Vec2, k: i64) -> i64 {{
        return self.x * k + self.y
    }}
    fn into_score(sink self, k: i64) -> i64 {{
        return self.score(k)
    }}
}}

struct Box[T] {{
    val: T,
}}

impl[T] Box[T] {{
    fn new(v: T) -> Self {{
        return Self {{ val: v }}
    }}
    fn get(self) -> T {{
        return self.val
    }}
    fn kind_code(self) -> i64 {{
        return 10
    }}
}}

impl Box[i64] {{
    fn kind_code(self) -> i64 {{
        return self.val * 2
    }}
}}

struct Pair[A, B] {{
    a: A,
    b: B,
}}

impl[A, B] Pair[A, B] {{
    fn make(a: A, b: B) -> Self {{
        return Self {{ a: a, b: b }}
    }}
    fn swap(self) -> Pair[B, A] {{
        return Pair[B, A] {{ a: self.b, b: self.a }}
    }}
}}

enum Maybe[T] {{
    Just(T),
    Nothing,
}}

impl[T] Maybe[T] {{
    fn unwrap_or(self, fb: T) -> T {{
        return match self {{
            Self.Just(v) => v,
            Self.Nothing => fb,
        }}
    }}
}}

fn main() -> i32 {{
    var v = Vec2.new({a0}, {b0})
    v.move_by({dx}, {dy})
    let s1 = v.into_score({k})
    let s2 = Vec2.new({a0}, {b0}).shifted({dx}, {dy}).score({k})
    let arr: [Vec2; 2] = [Vec2.new({p0x}, {p0y}), Vec2.new({p1x}, {p1y})]
    let arr_sum = arr[0].score({k}) + arr[1].score({k})
    let bi = Box[i64].new({tag_v})
    let bv = Box[Vec2].new(Vec2.new({a0}, {b0}))
    let mv = {m_ctor}
    let pr = Pair[i64, i64].make({sw_a}, {sw_b}).swap()
    let total = s1 + s2 + arr_sum + bi.kind_code() + (bv.get().score({k}) + bv.kind_code()) + mv.unwrap_or({fb}) + (pr.b + pr.a * 3)
    return i32(total & 127)
}}
"""
    return src, expected


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--pillc", required=True)
    ap.add_argument("--count", type=int, default=60)
    ap.add_argument("--seed", type=int, default=20261229)
    ap.add_argument("--no-linux", action="store_true")
    args = ap.parse_args()

    pillc = os.path.abspath(args.pillc)
    root = str(Path(__file__).resolve().parents[2])
    rng = random.Random(args.seed)
    use_linux = (not args.no_linux) and has_wsl()

    tmpdir = tempfile.mkdtemp(prefix="pill_m2_fuzz_")
    passed = 0
    try:
        for i in range(args.count):
            src, exp = gen_program(rng, i)
            src_path = os.path.join(tmpdir, f"c_{i}.pill")
            win_bin = os.path.join(tmpdir, f"c_{i}_mir.exe")
            ast_bin = os.path.join(tmpdir, f"c_{i}_ast.exe")
            with open(src_path, "w", encoding="utf-8") as f:
                f.write(src)

            b = subprocess.run([pillc, "build", src_path, "-o", win_bin], cwd=root, capture_output=True, text=True)
            if b.returncode != 0:
                print(f"FAIL case {i} (win MIR build): {b.stderr}{b.stdout}")
                return 1
            r = subprocess.run([win_bin], capture_output=True)
            if r.returncode != exp:
                print(f"FAIL case {i} (win MIR run): got {r.returncode}, want {exp}")
                return 1

            ba = subprocess.run([pillc, "build", "--ast", src_path, "-o", ast_bin], cwd=root, capture_output=True, text=True)
            if ba.returncode != 0:
                print(f"FAIL case {i} (win AST build): {ba.stderr}{ba.stdout}")
                return 1
            ra = subprocess.run([ast_bin], capture_output=True)
            if ra.returncode != exp:
                print(f"FAIL case {i} (win AST run): got {ra.returncode}, want {exp}")
                return 1

            if use_linux and i % 3 == 0:
                elf_path = os.path.join(tmpdir, f"c_{i}.elf")
                bl = subprocess.run([pillc, "build", "--target=linux", src_path, "-o", elf_path], cwd=root, capture_output=True, text=True)
                if bl.returncode != 0:
                    print(f"FAIL case {i} (linux build): {bl.stderr}{bl.stdout}")
                    return 1
                wsl_elf = win_to_wsl(elf_path)
                script = f"f=$(mktemp)\ncp '{wsl_elf}' \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\necho EXIT=$rc\n"
                rl = subprocess.run(["wsl", "bash", "-s"], input=script, capture_output=True, text=True)
                if f"EXIT={exp}" not in rl.stdout:
                    print(f"FAIL case {i} (linux run): got {rl.stdout!r}, want EXIT={exp}")
                    return 1
                os.remove(elf_path)

            os.remove(win_bin)
            os.remove(ast_bin)
            os.remove(src_path)
            passed += 1
    finally:
        shutil.rmtree(tmpdir, ignore_errors=True)

    linux_note = " + Linux (every 3rd)" if use_linux else " (Linux skipped)"
    print(f"OK: {passed}/{args.count} Stage 2 M2 method fuzz cases passed (Windows MIR + --ast{linux_note})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
