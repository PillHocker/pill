#!/usr/bin/env python3
"""Random-program differential & exact-reference fuzzer for Pill.

Suites:
  - int:    wrapping integer arithmetic, control flow, recursion, byte loops
  - float:  IEEE-754 f64/f32 ops, comparisons, casts, NaN, +/-Inf, -0.0
  - struct: structs passed, returned, nested, copied, mutated via inout
  - array:  pointer arrays across lengths 0..130 (u8, i32, i64, f64)

Compares Windows MIR, Windows --ast, and (with --linux) Linux ELF64 under WSL
against an exact Python reference evaluator. Automatically shrinks failures.
"""
import argparse
import math
import os
import random
import shutil
import struct
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

M64 = 1 << 64
M32 = 1 << 32
SAMPLE_BYTES = b"GET /a?b=1 HTTP/1.1\r\nHost: x.y\r\nQ" * 10


def s64(x: int) -> int:
    x &= M64 - 1
    return x - M64 if (x >> 63) else x


def u64(x: int) -> int:
    return x & (M64 - 1)


def s32(x: int) -> int:
    x &= M32 - 1
    return x - M32 if (x >> 31) else x


def f32(x: float) -> float:
    return struct.unpack("<f", struct.pack("<f", x))[0]


def f64_bits(x: float) -> int:
    return struct.unpack("<Q", struct.pack("<d", x))[0]


def f32_bits(x: float) -> int:
    return struct.unpack("<I", struct.pack("<f", x))[0]


def c_div_s64(a: int, b: int) -> int:
    # Truncating division toward zero (x86 idiv semantics).
    if b == 0:
        return 0
    q = abs(a) // abs(b)
    return s64(-q if (a < 0) ^ (b < 0) else q)


def c_mod_s64(a: int, b: int) -> int:
    if b == 0:
        return 0
    r = abs(a) % abs(b)
    return s64(-r if a < 0 else r)


def pill_int_lit(n: int) -> str:
    return str(n) if n >= 0 else f"(0 - {-n})"


def f64_to_i64_trunc(x: float) -> int:
    if math.isnan(x) or math.isinf(x):
        return 0
    if x >= 9223372036854774784.0 or x <= -9223372036854775808.0:
        return 0
    return int(math.trunc(x))


# ---------------------------------------------------------------------------
# 1. Integer / Control-flow / Recursion / Byte-count generator
# ---------------------------------------------------------------------------
INT_OPS = {
    "+": lambda a, b: a + b,
    "-": lambda a, b: a - b,
    "*": lambda a, b: a * b,
    "&": lambda a, b: a & b,
    "|": lambda a, b: a | b,
    "^": lambda a, b: a ^ b,
}
CMP_OPS = {
    "<": lambda a, b: a < b,
    "<=": lambda a, b: a <= b,
    ">": lambda a, b: a > b,
    ">=": lambda a, b: a >= b,
    "==": lambda a, b: a == b,
    "!=": lambda a, b: a != b,
}


def gen_int_program(seed: int):
    rng = random.Random(seed)
    np = rng.randint(1, 6)
    ps = [f"p{i}" for i in range(np)]
    ty = rng.choice(["i64", "i64", "i64", "i32"])
    wrap = s64 if ty == "i64" else s32

    def ex(sc, depth=0):
        if depth > 1 or rng.random() < 0.35:
            if rng.random() < 0.7:
                v = rng.choice(sc)
                return v, (lambda e, v=v: e[v])
            n = rng.randint(0, 50)
            return str(n), (lambda e, n=n: n)
        a, fa = ex(sc, depth + 1)
        b, fb = ex(sc, depth + 1)
        op = rng.choice("+-*&|^")
        return f"({a} {op} {b})", (lambda e, fa=fa, fb=fb, op=op: wrap(INT_OPS[op](fa(e), fb(e))))

    c_op = rng.choice(["<", "<="])
    lim = rng.randint(-1, 2)
    if rng.random() < 0.25:
        n0 = rng.randint(0, 99)
        b0, fb = str(n0), (lambda e, n0=n0: n0)
    elif rng.random() < 0.5:
        b0, fb = ex(ps)
    else:
        v0 = rng.choice(ps)
        b0, fb = v0, (lambda e, v0=v0: e[v0])

    swap = rng.random() < 0.3
    out = [f"fn f(" + ", ".join(f"{p}: {ty}" for p in ps) + f") -> {ty} {{"]
    if swap:
        out.append(f"    if p0 {'>' if c_op == '<=' else '>='} {pill_int_lit(lim)} {{")
    else:
        out.append(f"    if p0 {c_op} {pill_int_lit(lim)} {{ return {b0} }}")
    ind = "        " if swap else "    "

    def make_args():
        step = rng.randint(1, 3)
        a = [(f"p0 - {step}", lambda e, step=step: wrap(e["p0"] - step))]
        for _ in range(np - 1):
            a.append(ex(ps))
        return a

    def make_ret(kind):
        a = make_args()
        call = "f(" + ", ".join(x for x, _ in a) + ")"
        fa = [fn for _, fn in a]
        rec = lambda e, F, fa=fa: F([fn(e) for fn in fa])
        if kind == "tail":
            return call, rec
        x, fx = ex(ps)
        if kind == "add":
            if rng.random() < 0.5:
                return f"{x} + {call}", (lambda e, F, fx=fx, rec=rec: wrap(fx(e) + rec(e, F)))
            return f"{call} + {x}", (lambda e, F, fx=fx, rec=rec: wrap(rec(e, F) + fx(e)))
        if kind == "sub":
            return f"{call} - {x}", (lambda e, F, fx=fx, rec=rec: wrap(rec(e, F) - fx(e)))
        if kind == "rsub":
            return f"{x} - {call}", (lambda e, F, fx=fx, rec=rec: wrap(fx(e) - rec(e, F)))
        a2 = make_args()
        c2 = "f(" + ", ".join(y for y, _ in a2) + ")"
        f2 = [fn for _, fn in a2]
        op = rng.choice(["+", "+", "-", "^"])
        k = rng.randint(0, 9)
        m = rng.choice(["^", "*", "+"])
        return (
            f"({call} {m} {k}) {op} {c2}",
            lambda e, F, rec=rec, f2=f2, op=op, k=k, m=m: wrap(
                INT_OPS[op](wrap(INT_OPS[m](rec(e, F), k)), F([fn(e) for fn in f2]))
            ),
        )

    branches = []
    if rng.random() < 0.6:
        v = rng.choice(ps)
        n = rng.randint(0, 7)
        s1, f1 = make_ret(rng.choice(["tail", "add", "sub", "rsub"]))
        cc = rng.choice(list(CMP_OPS))
        out.append(f"{ind}if ({v} & 7) {cc} {n} {{ return {s1} }}")
        branches.append((v, cc, n, f1))

    dbl = rng.random() < 0.4
    s2, f2 = make_ret("dbl" if dbl else rng.choice(["tail", "add", "sub", "rsub"]))
    out.append(f"{ind}return {s2}")
    if swap:
        out += ["    }", f"    return {b0}"]
    out.append("}")

    def eval_f(args):
        e = dict(zip(ps, args))
        if CMP_OPS[c_op](e["p0"], lim):
            return fb(e)
        for v, cc, n, g in branches:
            if CMP_OPS[cc](e[v] & 7, n):
                return g(e, eval_f)
        return f2(e, eval_f)

    a0 = [rng.randint(5, 14 if dbl else 50)] + [rng.randint(0, 40) for _ in range(np - 1)]
    r_val = eval_f(a0)

    # Also test loops with break/continue & signed div/mod by non-zero constants.
    n_iters = rng.randint(4, 24)
    div_k = rng.choice([-7, -4, -3, -2, 2, 3, 4, 5, 7, 11])
    acc = rng.randint(-200, 200)
    acc_init = acc
    for idx in range(n_iters):
        if idx == n_iters - 2:
            continue
        q = c_div_s64(acc, div_k)
        rm = c_mod_s64(acc, div_k)
        acc = s64(acc + q - rm + idx * 3)

    # Byte counting loop across vector threshold lengths.
    cc = rng.choice(list(CMP_OPS))
    nd = rng.choice([0, 1, 10, 13, 32, 47, 80, 254, 255])
    L = rng.choice([0, 1, 15, 31, 32, 64, 127, 128, 129, 200])
    left = rng.random() < 0.3
    cond_b = f"{nd} {cc} s[i]" if left else f"s[i] {cc} {nd}"
    cnt_b = sum((CMP_OPS[cc](nd, x) if left else CMP_OPS[cc](x, nd)) for x in SAMPLE_BYTES[:L])

    lit = SAMPLE_BYTES.decode().replace("\r", "\\r").replace("\n", "\\n")
    out += [
        "fn count_b(s: [u8], len: usize) -> i64 {",
        "    var c: i64 = 0",
        "    var i: usize = 0",
        "    while i < len {",
        f"        if {cond_b} {{ c += 1 }}",
        "        i += 1",
        "    }",
        "    return c",
        "}",
        "fn loop_div(n: i64, init: i64) -> i64 {",
        "    var acc: i64 = init",
        "    var i: i64 = 0",
        "    while i < n {",
        "        if i == n - 2 { i += 1; continue }",
        f"        let q = acc / {pill_int_lit(div_k)}",
        f"        let rm = acc % {pill_int_lit(div_k)}",
        "        acc = acc + q - rm + i * 3",
        "        i += 1",
        "    }",
        "    return acc",
        "}",
        "fn main() -> i32 {",
        f'    let s = "{lit}"',
        f"    let r = f({', '.join(map(str, a0))})",
        f"    if count_b(s, {L}) != {cnt_b} {{ return 201 }}",
        f"    let d = loop_div({n_iters}, {pill_int_lit(acc_init)})",
        f"    if d != {pill_int_lit(acc)} {{ return 202 }}",
        "    return i32(r & 127)",
        "}",
    ]
    return "\n".join(out) + "\n", wrap(r_val) & 127


# ---------------------------------------------------------------------------
# 2. Float generator: f64/f32 ops, comparisons, casts, NaN, +/-Inf, -0.0
# ---------------------------------------------------------------------------
def gen_float_program(seed: int):
    rng = random.Random(seed)
    use_f32 = (seed % 3) == 2
    fty = "f32" if use_f32 else "f64"
    flt = f32 if use_f32 else (lambda x: float(x))

    # Build a small pool of finite non-zero float literals plus special values
    # constructed at runtime (0.0/0.0 -> NaN, 1.0/0.0 -> +Inf, -1.0/0.0 -> -Inf, -0.0).
    base_lits = [
        "0.0", "1.0", "2.0", "0.5", "0.25", "0.1", "0.3", "0.0075",
        "1.5", "3.25", "1e-5", "1.25e2", "7.5", "0.125", "12.75", "100.0",
    ]

    def rand_lit():
        if rng.random() < 0.6:
            s = rng.choice(base_lits)
            v = flt(float(s))
            if rng.random() < 0.4 and v != 0.0:
                return f"-{s}", flt(-v)
            return s, v
        mant = rng.randint(1, 99999)
        exp = rng.randint(-6, 4)
        s = f"{mant}e{exp}"
        v = flt(float(s))
        if rng.random() < 0.45:
            return f"-{s}", flt(-v)
        return s, v

    # Random mixed-argument function with 0..12 i64/f64/f32 parameters (tests Windows/Linux float ABI!)
    n_mix = rng.randint(0, 12)
    mix_tys = [rng.choice(["i64", "f64", "f32"]) for _ in range(n_mix)]
    mix_params = ", ".join(f"a{i}: {t}" for i, t in enumerate(mix_tys))
    mix_body = [f"fn mix_call({mix_params}) -> {fty} {{"]
    mix_body.append(f"    var acc: {fty} = 1.25")
    for i, t in enumerate(mix_tys):
        if t == "i64":
            mix_body.append(f"    acc = acc + {fty}(a{i}) * 0.5")
        elif t == fty:
            mix_body.append(f"    acc = acc + a{i} * 0.25")
        else:
            mix_body.append(f"    acc = acc + {fty}(a{i}) * 0.25")
    mix_body.append("    return acc")
    mix_body.append("}")

    def eval_mix_call(vals):
        acc = flt(1.25)
        for v, t in zip(vals, mix_tys):
            if t == "i64":
                acc = flt(acc + flt(flt(float(v)) * flt(0.5)))
            elif t == fty:
                acc = flt(acc + flt(v * flt(0.25)))
            else:
                acc = flt(acc + flt(flt(float(v)) * flt(0.25)))
        return acc

    n_vars = rng.randint(4, 12)
    var_names = [f"v{i}" for i in range(n_vars)]
    env = {}
    lines = mix_body + [
        f"fn helper(a: {fty}, b: {fty}, c: {fty}) -> {fty} {{",
        f"    let t1 = a * b + c",
        f"    let t2 = a - b",
        f"    if t2 == 0.0 {{ return t1 }}",
        f"    return t1 / t2",
        "}",
        "fn main() -> i32 {",
        f"    let z: {fty} = 0.0",
        f"    let one: {fty} = 1.0",
        f"    let neg_zero: {fty} = -z",
        f"    let pos_inf: {fty} = one / z",
        f"    let neg_inf: {fty} = -one / z",
        f"    let nan_v: {fty} = z / z",
    ]
    env["z"] = flt(0.0)
    env["one"] = flt(1.0)
    env["neg_zero"] = flt(-0.0)
    env["pos_inf"] = flt(math.inf)
    env["neg_inf"] = flt(-math.inf)
    env["nan_v"] = flt(math.nan)

    for vn in var_names:
        s, v = rand_lit()
        lines.append(f"    var {vn}: {fty} = {s}")
        env[vn] = v

    # Helper matching the Pill helper function exactly (no FMA).
    def eval_helper(a, b, c):
        t1 = flt(flt(a * b) + c)
        t2 = flt(a - b)
        if t2 == 0.0:
            return t1
        try:
            return flt(t1 / t2)
        except ZeroDivisionError:
            return flt(math.copysign(math.inf, t1) if t1 != 0.0 else math.nan)

    def safe_div(a, b):
        if b == 0.0:
            if math.isnan(a) or a == 0.0:
                return flt(math.nan)
            sign = -1.0 if (math.copysign(1.0, a) * math.copysign(1.0, b) < 0) else 1.0
            return flt(math.copysign(math.inf, sign))
        return flt(a / b)

    def safe_op(op, a, b):
        if op == "+":
            return flt(a + b)
        if op == "-":
            return flt(a - b)
        if op == "*":
            return flt(a * b)
        return safe_div(a, b)

    # Random float arithmetic statements (kept mostly finite to test precision deeply,
    # with occasional special-value interactions).
    lines.append("    var score: u64 = 0")
    score = 0
    pool = list(var_names)

    n_stmts = rng.randint(10, 22)
    for step in range(n_stmts):
        kind = rng.random()
        dst = rng.choice(var_names)
        if kind < 0.55:
            a_name = rng.choice(pool)
            b_name = rng.choice(pool)
            op = rng.choice(["+", "-", "*", "/"])
            # Avoid accidental NaN/Inf poison in every single statement; test specials explicitly too.
            if op == "/" and env[b_name] == 0.0:
                op = "+"
            nv = safe_op(op, env[a_name], env[b_name])
            if not math.isfinite(nv) and rng.random() < 0.7:
                op = rng.choice(["+", "-"])
                nv = safe_op(op, env[a_name], env[b_name])
            lines.append(f"    {dst} = {a_name} {op} {b_name}")
            env[dst] = nv
        elif kind < 0.70:
            a_name = rng.choice(pool)
            lines.append(f"    {dst} = -{a_name}")
            env[dst] = flt(-env[a_name])
        elif kind < 0.80:
            a_name = rng.choice(pool)
            b_name = rng.choice(pool)
            c_name = rng.choice(pool)
            lines.append(f"    {dst} = helper({a_name}, {b_name}, {c_name})")
            env[dst] = eval_helper(env[a_name], env[b_name], env[c_name])
        elif kind < 0.90:
            # Call mix_call with 0..12 mixed i64/f64/f32 arguments while all var_names stay live!
            arg_exprs = []
            arg_vals = []
            for t in mix_tys:
                if t == "i64":
                    iv = rng.randint(-50, 50)
                    arg_exprs.append(str(iv))
                    arg_vals.append(iv)
                elif t == fty:
                    an = rng.choice(pool)
                    av = env[an]
                    if not math.isfinite(av):
                        arg_exprs.append("1.5")
                        arg_vals.append(flt(1.5))
                    else:
                        arg_exprs.append(an)
                        arg_vals.append(av)
                else:
                    s_lit, v_lit = rand_lit()
                    if t == "f32":
                        v_lit = f32(float(s_lit))
                    else:
                        v_lit = float(s_lit)
                    arg_exprs.append(s_lit)
                    arg_vals.append(v_lit)
            lines.append(f"    {dst} = mix_call({', '.join(arg_exprs)})")
            env[dst] = eval_mix_call(arg_vals)
        else:
            # Cast round-trip: float -> i64 -> float (only when finite and in safe range)
            a_name = rng.choice(pool)
            av = env[a_name]
            if math.isfinite(av) and abs(av) < 1e9:
                iv = f64_to_i64_trunc(av)
                nv = flt(float(iv))
                lines.append(f"    {dst} = {fty}(i64({a_name}))")
                env[dst] = nv
            else:
                # Width cast f32 <-> f64
                if use_f32:
                    nv = f32(float(av))
                    lines.append(f"    {dst} = f32(f64({a_name}))")
                else:
                    nv = float(f32(av))
                    lines.append(f"    {dst} = f64(f32({a_name}))")
                env[dst] = nv

        # Keep values from running away to Inf so later ops stay interesting.
        if math.isfinite(env[dst]) and abs(env[dst]) > 1e6:
            s_lit, v_lit = rand_lit()
            lines.append(f"    {dst} = {s_lit}")
            env[dst] = v_lit

    # Small loop over floats (tests loop-carried float values).
    loop_n = rng.randint(3, 12)
    lv = var_names[0]
    step_s, step_v = rand_lit()
    lines.append(f"    var li: i64 = 0")
    lines.append(f"    while li < {loop_n} {{")
    lines.append(f"        {lv} = {lv} * 0.5 + {step_s}")
    lines.append(f"        li += 1")
    lines.append(f"    }}")
    for _ in range(loop_n):
        env[lv] = flt(flt(env[lv] * flt(0.5)) + step_v)

    # Explicit comparisons on normal values AND special values (NaN, +Inf, -Inf, -0.0).
    special_pairs = [
        ("nan_v", "nan_v"),
        ("nan_v", "one"),
        ("one", "nan_v"),
        ("pos_inf", "pos_inf"),
        ("pos_inf", "neg_inf"),
        ("neg_inf", "one"),
        ("neg_zero", "z"),
        ("z", "neg_zero"),
        (var_names[0], var_names[1]),
        (var_names[2], var_names[3]),
    ]
    bit_pos = 0
    for a_name, b_name in special_pairs:
        cmp_op = rng.choice(["==", "!=", "<", "<=", ">", ">="])
        res = CMP_OPS[cmp_op](env[a_name], env[b_name])
        lines.append(f"    if {a_name} {cmp_op} {b_name} {{ score = score ^ {1 << (bit_pos % 30)} }}")
        if res:
            score ^= (1 << (bit_pos % 30))
        bit_pos += 1

    # Check -0.0 sign bit and arithmetic preserving -0.0 (e.g., -0.0 * 1.0 == -0.0, -0.0 + 0.0 == +0.0).
    lines.append(f"    var nz_mul: {fty} = neg_zero * one")
    lines.append(f"    var nz_add: {fty} = neg_zero + z")
    env["nz_mul"] = flt(env["neg_zero"] * env["one"])
    env["nz_add"] = flt(env["neg_zero"] + env["z"])

    # Mix raw IEEE-754 bits of every non-NaN variable into score!
    # (NaN payload bits can differ across hardware/instructions, so check NaN via x != x instead.)
    for vn in var_names + ["nz_mul", "nz_add", "pos_inf", "neg_inf"]:
        v = env[vn]
        if math.isnan(v):
            lines.append(f"    if {vn} != {vn} {{ score = score ^ 0x5A5A }}")
            score ^= 0x5A5A
        else:
            if use_f32:
                b = f32_bits(v)
                lines.append(f"    var tmp_{vn}: f32 = {vn}")
                lines.append(f"    score = (score * 31) ^ unsafe {{ u64(((&tmp_{vn}) as *u32)[0]) }}")
                score = u64(u64(score * 31) ^ b)
            else:
                b = f64_bits(v)
                lines.append(f"    var tmp_{vn}: f64 = {vn}")
                lines.append(f"    score = (score * 31) ^ unsafe {{ ((&tmp_{vn}) as *u64)[0] }}")
                score = u64(u64(score * 31) ^ b)

    # Fold score down to 0..126
    want = int((score ^ (score >> 7) ^ (score >> 14) ^ (score >> 28) ^ (score >> 42)) & 127)
    lines.append("    let ans = (score ^ (score >> 7) ^ (score >> 14) ^ (score >> 28) ^ (score >> 42)) & 127")
    lines.append("    return i32(ans)")
    lines.append("}")
    return "\n".join(lines) + "\n", want


# ---------------------------------------------------------------------------
# 3. Struct generator: passed, returned, nested, copied, inout-mutated
# ---------------------------------------------------------------------------
def gen_struct_program(seed: int):
    rng = random.Random(seed)
    a0 = rng.randint(-50, 50)
    b0 = rng.randint(-50, 50)
    c0 = rng.randint(-50, 50)
    d0 = rng.randint(-50, 50)
    f0 = float(rng.randint(-20, 20)) * 0.5
    k1 = rng.randint(1, 9)
    k2 = rng.randint(1, 9)
    iters = rng.randint(3, 15)

    # Exact Python model of the structs & functions below.
    def make_inner(x, y):
        return {"x": s64(x), "y": s64(y)}

    def make_outer(x, y, z, w, f):
        return {"in1": make_inner(x, y), "in2": make_inner(z, w), "scale": float(f)}

    def sum_inner(p):
        return s64(p["x"] * 3 + p["y"] * 5)

    def combine(a, b):
        return make_inner(s64(a["x"] + b["y"]), s64(a["y"] - b["x"]))

    def bump_inner(p, delta):
        p["x"] = s64(p["x"] + delta)
        p["y"] = s64(p["y"] ^ (delta * 7))

    def step_outer(o, n):
        bump_inner(o["in1"], n)
        c = combine(o["in1"], o["in2"])
        o["in2"] = {"x": c["x"], "y": c["y"]}
        o["scale"] = float(o["scale"] + 0.25)

    o = make_outer(a0, b0, c0, d0, f0)
    # Copy by value: mutating copy must not affect original!
    copy_o = {
        "in1": dict(o["in1"]),
        "in2": dict(o["in2"]),
        "scale": o["scale"],
    }
    bump_inner(copy_o["in1"], k1)
    for i in range(iters):
        step_outer(o, s64(i + k2))

    # Return nested struct by value from helper
    def rebuild(p, q):
        return make_outer(
            s64(p["in1"]["x"] + q["in2"]["x"]),
            s64(p["in1"]["y"] - q["in2"]["y"]),
            s64(p["in2"]["x"] ^ q["in1"]["x"]),
            s64(p["in2"]["y"] + q["in1"]["y"]),
            float(p["scale"] + q["scale"]),
        )

    final_o = rebuild(o, copy_o)
    s_val = s64(
        sum_inner(final_o["in1"])
        + sum_inner(final_o["in2"]) * 7
        + f64_to_i64_trunc(final_o["scale"] * 4.0)
    )
    want = int((u64(s_val) ^ (u64(s_val) >> 8) ^ (u64(s_val) >> 16)) & 127)

    src = f"""struct Inner {{
    x: i64,
    y: i64,
}}

struct Outer {{
    in1: Inner,
    in2: Inner,
    scale: f64,
}}

fn make_inner(x: i64, y: i64) -> Inner {{
    return Inner {{ x: x, y: y }}
}}

fn make_outer(x: i64, y: i64, z: i64, w: i64, f: f64) -> Outer {{
    return Outer {{
        in1: make_inner(x, y),
        in2: make_inner(z, w),
        scale: f,
    }}
}}

fn sum_inner(p: Inner) -> i64 {{
    return p.x * 3 + p.y * 5
}}

fn combine(a: Inner, b: Inner) -> Inner {{
    return make_inner(a.x + b.y, a.y - b.x)
}}

fn bump_inner(p: inout Inner, delta: i64) {{
    p.x = p.x + delta
    p.y = p.y ^ (delta * 7)
}}

fn step_outer(o: inout Outer, n: i64) {{
    bump_inner(inout o.in1, n)
    let c = combine(o.in1, o.in2)
    o.in2 = c
    o.scale = o.scale + 0.25
}}

fn rebuild(p: Outer, q: Outer) -> Outer {{
    return make_outer(
        p.in1.x + q.in2.x,
        p.in1.y - q.in2.y,
        p.in2.x ^ q.in1.x,
        p.in2.y + q.in1.y,
        p.scale + q.scale,
    )
}}

fn main() -> i32 {{
    var o = make_outer({pill_int_lit(a0)}, {pill_int_lit(b0)}, {pill_int_lit(c0)}, {pill_int_lit(d0)}, {f0:.1f})
    var copy_o = o
    bump_inner(inout copy_o.in1, {k1})
    var i: i64 = 0
    while i < {iters} {{
        step_outer(inout o, i + {k2})
        i += 1
    }}
    let final_o = rebuild(o, copy_o)
    let s = sum_inner(final_o.in1) + sum_inner(final_o.in2) * 7 + i64(final_o.scale * 4.0)
    let u = u64(s)
    return i32((u ^ (u >> 8) ^ (u >> 16)) & 127)
}}
"""
    return src, want


# ---------------------------------------------------------------------------
# 4. Pointer-array generator covering EVERY length 0..130
# ---------------------------------------------------------------------------
def gen_array_program(seed: int):
    rng = random.Random(seed)
    # Deterministic coverage: seeds 0..130 cover every length 0..130 exactly!
    length = seed if seed <= 130 else rng.randint(0, 130)
    elem_kind = rng.choice(["u8", "i32", "i64", "f64"])
    needle = rng.randint(0, 250)
    mul = rng.randint(1, 7)
    add = rng.randint(1, 29)
    cmp_op = rng.choice(["==", "!=", "<", "<=", ">", ">="])

    if elem_kind == "u8":
        arr = [((i * mul + add) & 255) for i in range(length)]
        cnt = sum(1 for x in arr if CMP_OPS[cmp_op](x, needle))
        total = s64(sum(arr))
        want = int(u64(total ^ (cnt * 13)) & 127)
        src = f"""fn fill_u8(p: *mut u8, n: usize) {{
    var i: usize = 0
    while i < n {{
        p[i] = u8((i64(i) * {mul} + {add}) & 255)
        i += 1
    }}
}}
fn count_u8(p: *u8, n: usize) -> i64 {{
    var c: i64 = 0
    var i: usize = 0
    while i < n {{
        if p[i] {cmp_op} {needle} {{ c += 1 }}
        i += 1
    }}
    return c
}}
fn sum_u8(p: *u8, n: usize) -> i64 {{
    var s: i64 = 0
    var i: usize = 0
    while i < n {{
        s += i64(p[i])
        i += 1
    }}
    return s
}}
fn main() -> i32 {{
    let n: usize = {length}
    let buf = alloc(n + 16)
    fill_u8(buf, n)
    let c = count_u8(buf, n)
    let s = sum_u8(buf, n)
    free(buf)
    if c != {cnt} {{ return 201 }}
    if s != {pill_int_lit(total)} {{ return 202 }}
    return i32(u64(s ^ (c * 13)) & 127)
}}
"""
    elif elem_kind == "i32":
        arr = [s32(i * mul - add) for i in range(length)]
        arr2 = [s32(x * 3 + 1) for x in arr]
        total = s64(sum(arr2))
        want = int(u64(total) & 127)
        src = f"""fn work_i32(p: *mut i32, q: *mut i32, n: usize) -> i64 {{
    var i: usize = 0
    while i < n {{
        p[i] = i32(i64(i) * {mul} - {add})
        i += 1
    }}
    i = 0
    while i < n {{
        q[i] = p[i] * 3 + 1
        i += 1
    }}
    var s: i64 = 0
    i = 0
    while i < n {{
        s += i64(q[i])
        i += 1
    }}
    return s
}}
fn main() -> i32 {{
    let n: usize = {length}
    let p = alloc((n + 4) * 4) as *mut i32
    let q = alloc((n + 4) * 4) as *mut i32
    let s = work_i32(p, q, n)
    free(p as *mut u8)
    free(q as *mut u8)
    if s != {pill_int_lit(total)} {{ return 201 }}
    return i32(u64(s) & 127)
}}
"""
    elif elem_kind == "i64":
        arr = [s64(i * mul - add * 3) for i in range(length)]
        total = 0
        for idx, x in enumerate(arr):
            total = s64(total + s64(x * (idx + 1)))
        want = int((u64(total) ^ (u64(total) >> 7)) & 127)
        src = f"""fn work_i64(p: *mut i64, n: usize) -> i64 {{
    var i: usize = 0
    while i < n {{
        p[i] = i64(i) * {mul} - {add * 3}
        i += 1
    }}
    var s: i64 = 0
    i = 0
    while i < n {{
        s += p[i] * (i64(i) + 1)
        i += 1
    }}
    return s
}}
fn main() -> i32 {{
    let n: usize = {length}
    let p = alloc((n + 4) * 8) as *mut i64
    let s = work_i64(p, n)
    free(p as *mut u8)
    if s != {pill_int_lit(total)} {{ return 201 }}
    return i32((u64(s) ^ (u64(s) >> 7)) & 127)
}}
"""
    else:  # f64
        xs = [float(i) * 0.25 - 1.5 for i in range(length)]
        ys = [float(i) * 0.5 + 2.0 for i in range(length)]
        a = 1.25
        for i in range(length):
            ys[i] = a * xs[i] + ys[i]
        total = 0.0
        for y in ys:
            total = total + y
        bits = f64_bits(total)
        want = int((bits ^ (bits >> 13) ^ (bits >> 29) ^ (bits >> 47)) & 127)
        src = f"""fn saxpy(x: *f64, y: *mut f64, n: usize, a: f64) {{
    var i: usize = 0
    while i < n {{
        y[i] = a * x[i] + y[i]
        i += 1
    }}
}}
fn main() -> i32 {{
    let n: usize = {length}
    let x = alloc((n + 4) * 8) as *mut f64
    let y = alloc((n + 4) * 8) as *mut f64
    var i: usize = 0
    while i < n {{
        x[i] = f64(i) * 0.25 - 1.5
        y[i] = f64(i) * 0.5 + 2.0
        i += 1
    }}
    saxpy(x as *f64, y, n, 1.25)
    var s: f64 = 0.0
    i = 0
    while i < n {{
        s = s + y[i]
        i += 1
    }}
    free(x as *mut u8)
    free(y as *mut u8)
    let bits = ((&s) as *u64)[0]
    if bits != 0x{bits:x} {{ return 201 }}
    return i32((bits ^ (bits >> 13) ^ (bits >> 29) ^ (bits >> 47)) & 127)
}}
"""
    return src, want


# Note: Pill programs using alloc/free need a tiny pure-Pill bump allocator (works identically
# on Windows AND Linux without OS imports!). Wrap `alloc`/`free` cleanly for `array` suite.
ARRAY_ALLOC_PRELUDE = """// Tiny static-free stack-less bump allocator using raw stack arrays is not needed;
// on both Windows & Linux we can pass stack-allocated struct buffers of 140 elements.
"""


def gen_array_program_portable(seed: int):
    """Generates a self-contained zero-import pointer-array program covering length 0..130."""
    rng = random.Random(seed)
    length = seed if seed <= 130 else rng.randint(0, 130)
    elem_kind = rng.choice(["u8", "i32", "i64", "f64"])
    needle = rng.randint(0, 250)
    mul = rng.randint(1, 7)
    add = rng.randint(1, 29)
    cmp_op = rng.choice(["==", "!=", "<", "<=", ">", ">="])

    # A 1088-byte struct provides an aligned scratch buffer on the stack on BOTH Windows & Linux
    # without needing OS-specific heap imports.
    buf_struct = (
        "struct Buf16 { a0: u64, a1: u64, a2: u64, a3: u64, a4: u64, a5: u64, a6: u64, a7: u64,\n"
        "               b0: u64, b1: u64, b2: u64, b3: u64, b4: u64, b5: u64, b6: u64, b7: u64 }\n"
        "struct Buf144 { c0: Buf16, c1: Buf16, c2: Buf16, c3: Buf16, c4: Buf16,\n"
        "                c5: Buf16, c6: Buf16, c7: Buf16, c8: Buf16 }\n"
        "fn zero_buf16() -> Buf16 {\n"
        "    return Buf16 { a0: 0, a1: 0, a2: 0, a3: 0, a4: 0, a5: 0, a6: 0, a7: 0,\n"
        "                   b0: 0, b1: 0, b2: 0, b3: 0, b4: 0, b5: 0, b6: 0, b7: 0 }\n"
        "}\n"
        "fn zero_buf() -> Buf144 {\n"
        "    let z = zero_buf16()\n"
        "    return Buf144 { c0: z, c1: z, c2: z, c3: z, c4: z, c5: z, c6: z, c7: z, c8: z }\n"
        "}\n"
    )

    if elem_kind == "u8":
        arr = [((i * mul + add) & 255) for i in range(length)]
        cnt = sum(1 for x in arr if CMP_OPS[cmp_op](x, needle))
        total = s64(sum(arr))
        want = int(u64(total ^ (cnt * 13)) & 127)
        src = buf_struct + f"""fn fill_u8(p: *mut u8, n: usize) {{
    unsafe {{
        var i: usize = 0
        while i < n {{
            p[i] = u8((i64(i) * {mul} + {add}) & 255)
            i += 1
        }}
    }}
}}
fn count_u8(p: *u8, n: usize) -> i64 {{
    unsafe {{
        var c: i64 = 0
        var i: usize = 0
        while i < n {{
            if p[i] {cmp_op} {needle} {{ c += 1 }}
            i += 1
        }}
        return c
    }}
}}
fn sum_u8(p: *u8, n: usize) -> i64 {{
    unsafe {{
        var s: i64 = 0
        var i: usize = 0
        while i < n {{
            s += i64(p[i])
            i += 1
        }}
        return s
    }}
}}
fn main() -> i32 {{
    var stor = zero_buf()
    let buf = unsafe {{ (&stor) as *mut u8 }}
    let n: usize = {length}
    fill_u8(buf, n)
    let c = count_u8(buf as *u8, n)
    let s = sum_u8(buf as *u8, n)
    if c != {cnt} {{ return 201 }}
    if s != {pill_int_lit(total)} {{ return 202 }}
    return i32(u64(s ^ (c * 13)) & 127)
}}
"""
    elif elem_kind == "i32":
        arr = [s32(i * mul - add) for i in range(length)]
        arr2 = [s32(x * 3 + 1) for x in arr]
        total = s64(sum(arr2))
        want = int(u64(total) & 127)
        src = buf_struct + f"""fn work_i32(p: *mut i32, q: *mut i32, n: usize) -> i64 {{
    unsafe {{
        var i: usize = 0
        while i < n {{
            p[i] = i32(i64(i) * {mul} - {add})
            i += 1
        }}
        i = 0
        while i < n {{
            q[i] = p[i] * 3 + 1
            i += 1
        }}
        var s: i64 = 0
        i = 0
        while i < n {{
            s += i64(q[i])
            i += 1
        }}
        return s
    }}
}}
fn main() -> i32 {{
    var s1 = zero_buf()
    var s2 = zero_buf()
    let p = unsafe {{ (&s1) as *mut i32 }}
    let q = unsafe {{ (&s2) as *mut i32 }}
    let n: usize = {length}
    let s = work_i32(p, q, n)
    if s != {pill_int_lit(total)} {{ return 201 }}
    return i32(u64(s) & 127)
}}
"""
    elif elem_kind == "i64":
        arr = [s64(i * mul - add * 3) for i in range(length)]
        total = 0
        for idx, x in enumerate(arr):
            total = s64(total + s64(x * (idx + 1)))
        want = int((u64(total) ^ (u64(total) >> 7)) & 127)
        src = buf_struct + f"""fn work_i64(p: *mut i64, n: usize) -> i64 {{
    unsafe {{
        var i: usize = 0
        while i < n {{
            p[i] = i64(i) * {mul} - {add * 3}
            i += 1
        }}
        var s: i64 = 0
        i = 0
        while i < n {{
            s += p[i] * (i64(i) + 1)
            i += 1
        }}
        return s
    }}
}}
fn main() -> i32 {{
    var stor = zero_buf()
    let p = unsafe {{ (&stor) as *mut i64 }}
    let n: usize = {length}
    let s = work_i64(p, n)
    if s != {pill_int_lit(total)} {{ return 201 }}
    return i32((u64(s) ^ (u64(s) >> 7)) & 127)
}}
"""
    else:
        xs = [float(i) * 0.25 - 1.5 for i in range(length)]
        ys = [float(i) * 0.5 + 2.0 for i in range(length)]
        a = 1.25
        for i in range(length):
            ys[i] = a * xs[i] + ys[i]
        total = 0.0
        for y in ys:
            total = total + y
        bits = f64_bits(total)
        want = int((bits ^ (bits >> 13) ^ (bits >> 29) ^ (bits >> 47)) & 127)
        src = buf_struct + f"""fn saxpy(x: *f64, y: *mut f64, n: usize, a: f64) {{
    unsafe {{
        var i: usize = 0
        while i < n {{
            y[i] = a * x[i] + y[i]
            i += 1
        }}
    }}
}}
fn main() -> i32 {{
    var sx = zero_buf()
    var sy = zero_buf()
    var s: f64 = 0.0
    unsafe {{
        let x = (&sx) as *mut f64
        let y = (&sy) as *mut f64
        let n: usize = {length}
        var i: usize = 0
        while i < n {{
            x[i] = f64(i) * 0.25 - 1.5
            y[i] = f64(i) * 0.5 + 2.0
            i += 1
        }}
        saxpy(x as *f64, y, n, 1.25)
        i = 0
        while i < n {{
            s = s + y[i]
            i += 1
        }}
    }}
    let bits = unsafe {{ ((&s) as *u64)[0] }}
    if bits != 0x{bits:x} {{ return 201 }}
    return i32((bits ^ (bits >> 13) ^ (bits >> 29) ^ (bits >> 47)) & 127)
}}
"""
    return src, want


GENERATORS = {
    "int": gen_int_program,
    "float": gen_float_program,
    "struct": gen_struct_program,
    "array": gen_array_program_portable,
}


# ---------------------------------------------------------------------------
# Build, run, WSL Linux check, and automatic statement shrinker
# ---------------------------------------------------------------------------
def build_and_run_win(pillc: str, src: str, tmp: Path, tag: str, extra_args):
    pill_p = tmp / f"{tag}.pill"
    exe_p = tmp / f"{tag}.exe"
    pill_p.write_text(src, encoding="utf-8", newline="\n")
    if exe_p.exists():
        exe_p.unlink()
    cmd = [pillc, "build", *extra_args, str(pill_p), "-o", str(exe_p)]
    q = subprocess.run(cmd, capture_output=True, text=True)
    if q.returncode != 0 or not exe_p.exists():
        return ("build_err", (q.stdout + q.stderr).strip()[:300])
    try:
        r = subprocess.run([str(exe_p)], timeout=10)
        return ("ok", r.returncode)
    except subprocess.TimeoutExpired:
        return ("timeout", None)


def build_linux_elf(pillc: str, src: str, tmp: Path, tag: str, extra_args):
    pill_p = tmp / f"{tag}.pill"
    elf_p = tmp / f"{tag}.elf"
    if not pill_p.exists():
        pill_p.write_text(src, encoding="utf-8", newline="\n")
    if elf_p.exists():
        elf_p.unlink()
    cmd = [pillc, "build", "--target", "linux", *extra_args, str(pill_p), "-o", str(elf_p)]
    q = subprocess.run(cmd, capture_output=True, text=True)
    if q.returncode != 0 or not elf_p.exists():
        return ("build_err", (q.stdout + q.stderr).strip()[:300])
    return ("ok", elf_p)


def win_to_wsl_path(p: Path) -> str:
    s = str(p.resolve()).replace("\\", "/")
    if len(s) >= 2 and s[1] == ":":
        return f"/mnt/{s[0].lower()}{s[2:]}"
    return s


def run_linux_batch(elf_dir: Path, expected_map: dict):
    """Run all built Linux ELFs inside WSL in one shell invocation and return mismatches."""
    exp_file = elf_dir / "linux_exp.txt"
    lines = [f"{tag} {want}" for tag, want in sorted(expected_map.items())]
    exp_file.write_text("\n".join(lines) + "\n", encoding="utf-8", newline="\n")
    wsl_dir = win_to_wsl_path(elf_dir)
    script = f"""set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
while read -r tag want; do
    [ -n "$tag" ] || continue
    cp "{wsl_dir}/$tag.elf" "$tmp/$tag"
    chmod +x "$tmp/$tag"
    got=0
    timeout 10 "$tmp/$tag" || got=$?
    if [ "$got" -ne "$want" ]; then
        echo "MISMATCH $tag want=$want got=$got"
    fi
    rm -f "$tmp/$tag"
done < "{wsl_dir}/linux_exp.txt"
echo "DONE"
"""
    p = subprocess.run(["wsl", "bash"], input=script.encode("utf-8"), capture_output=True)
    stdout = p.stdout.decode("utf-8", errors="replace")
    stderr = p.stderr.decode("utf-8", errors="replace")
    if p.returncode != 0 or "DONE" not in stdout:
        raise RuntimeError(f"WSL batch failed (rc={p.returncode}):\n{stdout}\n{stderr}")
    bad = []
    for line in stdout.splitlines():
        if line.startswith("MISMATCH "):
            bad.append(line)
    return bad


def shrink_program(pillc: str, src: str, tmp: Path, mode: str, extra_args):
    """Remove lines/statements while the failure (MIR vs AST mismatch or build error) remains."""
    lines = src.splitlines()
    # Only shrink when MIR and --ast actually disagree (or MIR fails to build while --ast builds).
    init_mir = build_and_run_win(pillc, src, tmp, "shrink_mir", extra_args)
    init_ast = build_and_run_win(pillc, src, tmp, "shrink_ast", ["--ast"])
    if mode == "build_err":
        if not (init_mir[0] == "build_err" and init_ast[0] == "ok"):
            return src
    else:
        if init_mir[0] != "ok" or init_ast[0] != "ok" or init_mir[1] == init_ast[1]:
            return src

    def still_fails(cand_lines):
        if not any("return " in l for l in cand_lines):
            return False
        cand = "\n".join(cand_lines) + "\n"
        r_mir = build_and_run_win(pillc, cand, tmp, "shrink_mir", extra_args)
        r_ast = build_and_run_win(pillc, cand, tmp, "shrink_ast", ["--ast"])
        if mode == "build_err":
            return r_mir[0] == "build_err" and r_ast[0] == "ok"
        if r_mir[0] != "ok" or r_ast[0] != "ok":
            return False
        return r_mir[1] != r_ast[1]

    changed = True
    while changed:
        changed = False
        i = len(lines) - 1
        while i >= 0:
            for chunk in (8, 4, 2, 1):
                cand = lines[:i] + lines[i + chunk :]
                if len(cand) < len(lines) and still_fails(cand):
                    lines = cand
                    changed = True
                    break
            i -= 1
    return "\n".join(lines) + "\n"


def main():
    ap = argparse.ArgumentParser(description="Random-program fuzzer for Pill")
    ap.add_argument("--pillc", default="./pillc.exe", help="Path to pillc executable")
    ap.add_argument("--suite", default="all", help="Comma-separated: int,float,struct,array,all")
    ap.add_argument("--count", type=int, default=300, help="Programs per suite")
    ap.add_argument("--seed", type=int, default=0, help="Starting seed")
    ap.add_argument("--workers", type=int, default=4, help="Parallel build/run workers")
    ap.add_argument("--linux", action="store_true", help="Also build & run Linux ELF64 under WSL")
    ap.add_argument("--no-ast", action="store_true", help="Skip --ast backend comparison")
    ap.add_argument("--extra-flag", action="append", default=[], help="Extra flag passed to pillc MIR build")
    ap.add_argument("--no-shrink", action="store_true", help="Do not shrink failing programs")
    args = ap.parse_args()

    suites = list(GENERATORS.keys()) if args.suite == "all" else [s.strip() for s in args.suite.split(",") if s.strip()]
    for s in suites:
        if s not in GENERATORS:
            raise SystemExit(f"Unknown suite {s!r}; choose from {list(GENERATORS)}")

    pillc = str(Path(args.pillc).resolve())
    if not os.path.exists(pillc):
        raise SystemExit(f"Compiler not found: {pillc}")

    total_checked = 0
    total_failures = 0

    with tempfile.TemporaryDirectory(prefix="pill_fuzz_") as d:
        tmp = Path(d)
        for suite in suites:
            gen_fn = GENERATORS[suite]
            linux_expected = {}
            failures = []

            def run_one(idx: int):
                seed = args.seed + idx
                src, want = gen_fn(seed)
                tag = f"{suite}_{seed}"
                r_mir = build_and_run_win(pillc, src, tmp, tag + "_mir", args.extra_flag)
                r_ast = ("ok", want) if args.no_ast else build_and_run_win(pillc, src, tmp, tag + "_ast", ["--ast"])
                r_elf = None
                if args.linux:
                    r_elf = build_linux_elf(pillc, src, tmp, tag, args.extra_flag)
                return (seed, tag, src, want, r_mir, r_ast, r_elf)

            with ThreadPoolExecutor(max_workers=args.workers) as pool:
                results = list(pool.map(run_one, range(args.count)))

            distinct = set()
            for seed, tag, src, want, r_mir, r_ast, r_elf in results:
                total_checked += 1
                distinct.add(want)
                ok = True
                if r_mir != ("ok", want):
                    failures.append((suite, seed, "win_mir", want, r_mir, src))
                    ok = False
                if r_ast != ("ok", want):
                    failures.append((suite, seed, "win_ast", want, r_ast, src))
                    ok = False
                if args.linux:
                    if r_elf[0] != "ok":
                        failures.append((suite, seed, "linux_build", want, r_elf, src))
                        ok = False
                    else:
                        linux_expected[tag] = want

            linux_bad = []
            if args.linux and linux_expected:
                linux_bad = run_linux_batch(tmp, linux_expected)
                for line in linux_bad:
                    failures.append((suite, -1, "linux_run", line, None, ""))

            print(
                f"[{suite:6s}] ran={args.count} distinct_exits={len(distinct)} "
                f"win_fail={len(failures) - len(linux_bad)} linux_fail={len(linux_bad)}"
            )
            if failures:
                total_failures += len(failures)
                for suite_n, seed, where, want, got, src in failures[:3]:
                    print(f"  FAIL {suite_n} seed={seed} ({where}): want={want} got={got}")
                    if src and not args.no_shrink and where == "win_mir":
                        mode = "build_err" if (isinstance(got, tuple) and got[0] == "build_err") else "mismatch"
                        shrunk = shrink_program(pillc, src, tmp, mode, args.extra_flag)
                        print("  --- shrunk reproducer ---")
                        print(shrunk)
                        print("  --- end reproducer ---")

    if total_failures:
        print(f"FAILED: {total_failures} failure(s) across {total_checked} programs")
        sys.exit(1)
    print(f"PASS: {total_checked} programs checked with 0 mismatches")


if __name__ == "__main__":
    main()
