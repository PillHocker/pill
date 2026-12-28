#!/usr/bin/env python3
"""Differential random-program fuzzer for Stage 2 Milestone 1:
const constants, fixed arrays [T; N], and exhaustive match.

Pure Python stdlib only. All scratch binaries live in a TemporaryDirectory
and are deleted automatically on exit.
"""

import os
import random
import shutil
import subprocess
import sys
import tempfile
import time


def u8(x):
    return x & 0xFF


def i8(x):
    x &= 0xFF
    return x - 256 if x >= 128 else x


def i32(x):
    x &= 0xFFFFFFFF
    return x - 0x100000000 if x >= 0x80000000 else x


def gen_program(rng: random.Random):
    c_len = rng.randint(3, 6)
    c_a = rng.randint(-40, 40)
    c_b = rng.randint(1, 15)
    c_mul = rng.randint(2, 5)
    c_u8_lo = rng.randint(10, 90)
    c_u8_hi = rng.randint(c_u8_lo + 5, 190)
    c_i8_split = rng.randint(-80, 80)

    vals = [rng.randint(-50, 50) for _ in range(c_len)]
    mat0 = [rng.randint(-20, 20) for _ in range(3)]
    mat1 = [rng.randint(-20, 20) for _ in range(3)]
    b_in = rng.randint(0, 255)
    s_in = rng.randint(-128, 127)
    x_in = rng.randint(-20, 40)
    sl_lo = rng.randint(0, c_len - 2)
    sl_hi = rng.randint(sl_lo + 1, c_len)
    flag = rng.choice([True, False])
    ev_tag = rng.randint(0, 2)
    ev_a = rng.randint(-30, 30)
    ev_b = rng.randint(-30, 30)
    px = rng.randint(-10, 10)
    py = rng.randint(-10, 10)

    # Python ground truth
    c_k = i32(c_a + c_b * c_mul)
    arr = list(vals)
    arr[sl_lo] = i32(arr[sl_lo] + c_k)
    arr_sum = i32(sum(arr))
    for_sum = i32(sum(arr))
    sl_sum = i32(sum(arr[sl_lo:sl_hi]))
    mat_sum = i32(sum(mat0) + sum(mat1))

    if b_in < c_u8_lo:
        cls_u8 = 11
    elif b_in <= c_u8_hi:
        cls_u8 = 22
    else:
        cls_u8 = 33

    if s_in < c_i8_split:
        cls_i8 = -7 if s_in < -100 else -3
    elif s_in == c_i8_split:
        cls_i8 = 0
    else:
        cls_i8 = 9 if s_in > 100 else 4

    if x_in in (-5, -2, 0, 2, 5):
        cls_x = 17
    elif x_in > 20:
        cls_x = i32(x_in - 20)
    else:
        cls_x = i32(x_in + 3)

    if ev_tag == 0:
        ev_res = 5
    elif ev_tag == 1:
        ev_res = ev_a * 2 if ev_a == ev_b else i32(ev_a - ev_b)
    else:
        ev_res = i32(ev_a + 100) if flag else i32(-ev_a)

    if px == 0:
        pt_res = i32(py * 3)
    elif py == 0:
        pt_res = i32(px * 4)
    else:
        pt_res = i32(px + py)

    expected = (arr_sum + for_sum + sl_sum + mat_sum + cls_u8 + cls_i8 + cls_x + ev_res + pt_res) & 0xFF
    expected_i32 = expected

    vals_lit = ", ".join(str(v) for v in vals)
    mat0_lit = ", ".join(str(v) for v in mat0)
    mat1_lit = ", ".join(str(v) for v in mat1)
    ev_ctor = {
        0: "E0",
        1: f"E1({ev_a}, {ev_b})",
        2: f"E2({ev_a}, {'true' if flag else 'false'})",
    }[ev_tag]

    src = f"""
const N: usize = {c_len}
const K: i32 = {c_a} + {c_b} * {c_mul}
const U_LO: u8 = {c_u8_lo}
const U_HI: u8 = {c_u8_hi}
const I_SPLIT: i8 = {c_i8_split}

enum Ev {{
    E0,
    E1(i32, i32),
    E2(i32, bool),
}}

struct Pt {{
    x: i32,
    y: i32,
}}

fn mutate_head(a: inout [i32; N]) {{
    a[{sl_lo}] = a[{sl_lo}] + K
}}

fn sum_arr(a: [i32; N]) -> i32 {{
    var s: i32 = 0
    for i in 0..a.len {{
        s += a[i]
    }}
    return s
}}

fn sum_for(a: [i32; N]) -> i32 {{
    var s: i32 = 0
    for v in a {{
        s += v
    }}
    return s
}}

fn eval_u8(b: u8) -> i32 {{
    return match b {{
        0..U_LO => 11,
        U_LO..=U_HI => 22,
        _ => 33,
    }}
}}

fn eval_i8(v: i8) -> i32 {{
    return match v {{
        -128..I_SPLIT if v < -100 => -7,
        -128..I_SPLIT => -3,
        I_SPLIT => 0,
        _ if v > 100 => 9,
        _ => 4,
    }}
}}

fn eval_x(x: i32) -> i32 {{
    return match x {{
        -5 | -2 | 0 | 2 | 5 => 17,
        n if n > 20 => n - 20,
        n => n + 3,
    }}
}}

fn eval_ev(e: Ev) -> i32 {{
    return match e {{
        E0 => 5,
        E1(a, b) if a == b => a * 2,
        E1(a, b) => a - b,
        E2(a, true) => a + 100,
        E2(a, false) => -a,
    }}
}}

fn eval_pt(p: Pt) -> i32 {{
    return match p {{
        Pt {{ x: 0, y }} => y * 3,
        Pt {{ x, y: 0 }} => x * 4,
        Pt {{ x, y }} => x + y,
    }}
}}

fn main() -> i32 {{
    var a: [i32; N] = [{vals_lit}]
    mutate_head(inout a)
    let sa = sum_arr(a)
    let sf = sum_for(a)
    let sl = a[{sl_lo}..{sl_hi}]
    var ss: i32 = 0
    for i in 0..sl.len {{
        ss += sl[i]
    }}
    let m: [[i32; 3]; 2] = [[{mat0_lit}], [{mat1_lit}]]
    let ms = m[0][0] + m[0][1] + m[0][2] + m[1][0] + m[1][1] + m[1][2]
    let total = sa + sf + ss + ms + eval_u8({b_in}) + eval_i8({s_in}) + eval_x({x_in}) + eval_ev({ev_ctor}) + eval_pt(Pt {{ x: {px}, y: {py} }})
    return total & 255
}}
"""
    return src, expected_i32


def main():
    count = int(sys.argv[1]) if len(sys.argv) > 1 else 300
    seed = int(sys.argv[2]) if len(sys.argv) > 2 else 20261227
    repo = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
    has_wsl = shutil.which("wsl") is not None
    rng = random.Random(seed)
    t0 = time.time()

    with tempfile.TemporaryDirectory(prefix="pill_s2m1_fuzz_") as tmp:
        pill0 = os.path.join(tmp, "pill0.exe")
        s1 = os.path.join(tmp, "s1.exe")
        pillc = os.path.join(tmp, "pillc.exe")

        subprocess.run(["go", "build", "-o", pill0, "."], cwd=os.path.join(repo, "bootstrap"), check=True)
        subprocess.run([pill0, "build", "compiler/main.pill", "-o", s1], cwd=repo, check=True)
        subprocess.run([s1, "build", "compiler/main.pill", "-o", pillc], cwd=repo, check=True)

        wsl_tmp = None
        if has_wsl:
            r_wp = subprocess.run(["wsl", "wslpath", "-a", tmp.replace("\\", "/")], capture_output=True, text=True)
            if r_wp.returncode == 0 and r_wp.stdout.strip():
                wsl_tmp = r_wp.stdout.strip()

        linux_checked = 0
        for i in range(count):
            src, exp = gen_program(rng)
            src_path = os.path.join(tmp, f"fuzz_{i}.pill")
            exe_mir = os.path.join(tmp, f"fuzz_{i}_mir.exe")
            exe_ast = os.path.join(tmp, f"fuzz_{i}_ast.exe")
            with open(src_path, "w", encoding="utf-8", newline="\n") as f:
                f.write(src)

            # 1. Windows MIR
            r_bm = subprocess.run([pillc, "build", src_path, "-o", exe_mir], cwd=repo, capture_output=True, text=True)
            if r_bm.returncode != 0:
                print(f"FAIL case {i} (win MIR build):\n{r_bm.stderr}\n{src}")
                return 1
            r_rm = subprocess.run([exe_mir], capture_output=True, text=True)
            if r_rm.returncode != exp:
                print(f"FAIL case {i} (win MIR): got {r_rm.returncode}, expected {exp}\n{src}")
                return 1

            # 2. Windows --ast
            r_ba = subprocess.run([pillc, "build", "--ast", src_path, "-o", exe_ast], cwd=repo, capture_output=True, text=True)
            if r_ba.returncode != 0:
                print(f"FAIL case {i} (win AST build):\n{r_ba.stderr}\n{src}")
                return 1
            r_ra = subprocess.run([exe_ast], capture_output=True, text=True)
            if r_ra.returncode != exp:
                print(f"FAIL case {i} (win AST): got {r_ra.returncode}, expected {exp}\n{src}")
                return 1

            # 3. Linux ELF64 via WSL (run every 10th case so 300 cases stay fast, >= 30 Linux checks)
            if wsl_tmp is not None and (i % 10 == 0):
                bin_lin = os.path.join(tmp, f"fuzz_{i}_lin")
                r_bl = subprocess.run([pillc, "build", "--target", "linux", src_path, "-o", bin_lin], cwd=repo, capture_output=True, text=True)
                if r_bl.returncode != 0:
                    print(f"FAIL case {i} (linux build):\n{r_bl.stderr}\n{src}")
                    return 1
                wsl_bin = f"{wsl_tmp}/fuzz_{i}_lin"
                script = (
                    "f=$(mktemp)\n"
                    f"cp '{wsl_bin}' \"$f\"\n"
                    "chmod +x \"$f\"\n"
                    "set +e\n"
                    "\"$f\"\n"
                    "rc=$?\n"
                    "rm -f \"$f\"\n"
                    "echo \"RC=$rc\"\n"
                )
                r_rl = subprocess.run(["wsl", "bash", "-s"], input=script, capture_output=True, text=True)
                rc_line = [ln for ln in r_rl.stdout.splitlines() if ln.startswith("RC=")]
                if not rc_line:
                    print(f"FAIL case {i} (linux run): stdout={r_rl.stdout!r} stderr={r_rl.stderr!r}")
                    return 1
                got_l = int(rc_line[-1][3:])
                if got_l != exp:
                    print(f"FAIL case {i} (linux): got {got_l}, expected {exp}\n{src}")
                    return 1
                os.remove(bin_lin)
                linux_checked += 1

            os.remove(src_path)
            os.remove(exe_mir)
            os.remove(exe_ast)

    dt = time.time() - t0
    print(f"STAGE2_M1_FUZZ_OK cases={count} win_mir={count} win_ast={count} linux={linux_checked} elapsed_s={dt:.2f}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
