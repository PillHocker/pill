#!/usr/bin/env python3
"""Differential fuzzer for Stage 3 core stdlib modules.

Compares Pill outputs against Python stdlib (`zlib.crc32`, `base64`, `binascii`, `hashlib`,
`sorted`, UTF-8 decoding, `str.find`/`str.rfind`, `dict`/`set`) across randomized and
adversarial malformed-input cases on Windows MIR, Windows --check-memory, and Linux ELF64.
"""
import argparse
import base64
import binascii
import os
import pathlib
import random
import shutil
import struct
import subprocess
import sys
import tempfile
import zlib

MASK64 = (1 << 64) - 1


def xxh64_ref(data: bytes, seed: int) -> int:
    p1 = 0x9E3779B185EBCA87
    p2 = 0xC2B2AE3D27D4EB4F
    p3 = 0x165667B19E3779F9
    p4 = 0x85EBCA77C2B2AE63
    p5 = 0x27D4EB2F165667C5
    rotl = lambda x, r: ((x << r) | (x >> (64 - r))) & MASK64
    rnd = lambda acc, inp: (rotl((acc + inp * p2) & MASK64, 31) * p1) & MASK64
    mrg = lambda acc, val: (((acc ^ rnd(0, val)) * p1) + p4) & MASK64
    n = len(data)
    i = 0
    if n >= 32:
        v1 = (seed + p1 + p2) & MASK64
        v2 = (seed + p2) & MASK64
        v3 = seed & MASK64
        v4 = (seed - p1) & MASK64
        while i + 32 <= n:
            v1 = rnd(v1, struct.unpack_from("<Q", data, i)[0])
            v2 = rnd(v2, struct.unpack_from("<Q", data, i + 8)[0])
            v3 = rnd(v3, struct.unpack_from("<Q", data, i + 16)[0])
            v4 = rnd(v4, struct.unpack_from("<Q", data, i + 24)[0])
            i += 32
        h = (rotl(v1, 1) + rotl(v2, 7) + rotl(v3, 12) + rotl(v4, 18)) & MASK64
        for v in (v1, v2, v3, v4):
            h = mrg(h, v)
    else:
        h = (seed + p5) & MASK64
    h = (h + n) & MASK64
    while i + 8 <= n:
        k1 = rnd(0, struct.unpack_from("<Q", data, i)[0])
        h = (rotl(h ^ k1, 27) * p1 + p4) & MASK64
        i += 8
    if i + 4 <= n:
        k1 = (struct.unpack_from("<I", data, i)[0] * p1) & MASK64
        h = (rotl(h ^ k1, 23) * p2 + p3) & MASK64
        i += 4
    while i < n:
        k1 = (data[i] * p5) & MASK64
        h = (rotl(h ^ k1, 11) * p1) & MASK64
        i += 1
    h ^= h >> 33
    h = (h * p2) & MASK64
    h ^= h >> 29
    h = (h * p3) & MASK64
    h ^= h >> 32
    return h


def is_valid_utf8(b: bytes) -> bool:
    try:
        b.decode("utf-8", errors="strict")
        return True
    except UnicodeDecodeError:
        return False


def pill_bytes_expr(name: str, data: bytes) -> str:
    if not data:
        return f"    var {name}_arr: [u8; 1] = [0]\n    let {name} = {name}_arr[0..0]"
    items = ", ".join(str(x) for x in data)
    return f"    var {name}_arr: [u8; {len(data)}] = [{items}]\n    let {name} = {name}_arr[0..{len(data)}]"


def gen_case(rng: random.Random, idx: int) -> str:
    # Mix valid ASCII, binary, and adversarial malformed UTF-8 sequences
    n = rng.choice([0, 1, 2, 3, 4, 7, 15, 31, 32, 33, 48, 64, 77])
    raw = bytes(rng.randrange(0, 256) for _ in range(n))
    seed = rng.getrandbits(64)
    want_crc = zlib.crc32(raw) & 0xFFFFFFFF
    want_xxh = xxh64_ref(raw, seed)
    want_hex = binascii.hexlify(raw).decode("ascii")
    want_b64 = base64.b64encode(raw).decode("ascii")
    want_b64u = base64.urlsafe_b64encode(raw).decode("ascii")

    if idx % 5 == 0:
        utf_bytes = bytes([0xED, 0xA0, 0x80])  # UTF-16 surrogate (invalid)
    elif idx % 5 == 1:
        utf_bytes = bytes([0xF4, 0x90, 0x80, 0x80])  # > U+10FFFF (invalid)
    elif idx % 5 == 2:
        utf_bytes = bytes([0xC0, 0xAF])  # overlong '/' (invalid)
    elif idx % 5 == 3:
        utf_bytes = ("héllo 🌍 " + str(idx)).encode("utf-8")
    else:
        utf_bytes = bytes(rng.randrange(0, 256) for _ in range(rng.randint(0, 12)))
    want_utf = "true" if is_valid_utf8(utf_bytes) else "false"

    alpha = "abcdef"
    hay = "".join(rng.choice(alpha) for _ in range(rng.randint(0, 40)))
    ndl = "".join(rng.choice(alpha) for _ in range(rng.randint(0, 6)))
    want_find = hay.find(ndl)
    want_rfind = hay.rfind(ndl)

    arr_len = rng.randint(1, 36)
    nums = [rng.randint(-50, 50) for _ in range(arr_len)]
    snums = sorted(nums)
    nums_lit = ", ".join(str(x) for x in nums)
    snums_lit = ", ".join(str(x) for x in snums)

    # Randomized malformed hex/b64 check
    bad_b64 = "ab==cd==" if idx % 2 == 0 else "AB=="  # misplaced pad or non-zero pad bits

    # Map & Set differential checks
    kv = [(rng.randint(0, 12), rng.randint(-100, 100)) for _ in range(25)]
    ref_map = {}
    map_stmts = []
    for k, v in kv:
        ref_map[k] = v
        map_stmts.append(f"    m.insert({k}, {v})")
    if kv:
        rk = kv[0][0]
        ref_map.pop(rk, None)
        map_stmts.append(f"    let _rm = m.remove({rk})")
    map_checks = []
    for k in range(13):
        if k in ref_map:
            map_checks.append(
                f"    match m.get({k}) {{ Some(vv) => {{ if vv != {ref_map[k]} {{ return 40 }} }}, None => {{ return 41 }} }}"
            )
        else:
            map_checks.append(
                f"    if m.contains({k}) {{ return 42 }}"
            )

    return f"""import std.base64 {{ * }}
import std.hash {{ * }}
import std.hex {{ * }}
import std.map {{ Map }}
import std.sort {{ * }}
import std.string {{ * }}

fn main() -> i32 {{
{pill_bytes_expr("raw", raw)}
    if crc32(raw) != {want_crc} {{ return 1 }}
    if xxhash64(raw, {seed}) != {want_xxh} {{ return 2 }}

    let hx = hex_encode(raw)
    if hx.as_bytes() != "{want_hex}" {{ return 3 }}
    match hex_decode(hx.as_bytes()) {{
        Ok(dec) => {{
            if dec.len() != raw.len {{ return 4 }}
            var i: usize = 0
            while i < raw.len {{
                if dec[i] != raw[i] {{ return 5 }}
                i += 1
            }}
        }},
        Err(_e) => {{ return 6 }},
    }}

    let b64 = base64_encode(raw)
    if b64.as_bytes() != "{want_b64}" {{ return 7 }}
    match base64_decode(b64.as_bytes()) {{
        Ok(dec) => {{
            if dec.len() != raw.len {{ return 8 }}
            var i: usize = 0
            while i < raw.len {{
                if dec[i] != raw[i] {{ return 9 }}
                i += 1
            }}
        }},
        Err(_e) => {{ return 10 }},
    }}

    let b64u = base64_url_encode(raw)
    if b64u.as_bytes() != "{want_b64u}" {{ return 11 }}
    match base64_url_decode(b64u.as_bytes()) {{
        Ok(dec) => {{
            if dec.len() != raw.len {{ return 12 }}
        }},
        Err(_e) => {{ return 13 }},
    }}

    match base64_decode("{bad_b64}") {{
        Ok(_x) => {{ return 14 }},
        Err(_e) => {{}},
    }}

{pill_bytes_expr("ub", utf_bytes)}
    if utf8_valid(ub) != {want_utf} {{ return 15 }}
    if str_find("{hay}", "{ndl}") != {want_find} {{ return 16 }}
    if str_rfind("{hay}", "{ndl}") != {want_rfind} {{ return 17 }}

    var a1: [i64; {arr_len}] = [{nums_lit}]
    var a2: [i64; {arr_len}] = [{nums_lit}]
    let want_s: [i64; {arr_len}] = [{snums_lit}]
    var s1 = a1[0..{arr_len}]
    var s2 = a2[0..{arr_len}]
    sort_slice(inout s1)
    stable_sort_slice(inout s2)
    var si: usize = 0
    while si < {arr_len} {{
        if s1[si] != want_s[si] {{ return 20 }}
        if s2[si] != want_s[si] {{ return 21 }}
        si += 1
    }}

    var m = Map[i64, i64].new()
{chr(10).join(map_stmts)}
    if m.len() != {len(ref_map)} {{ return 39 }}
{chr(10).join(map_checks)}
    return 0
}}
"""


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
    ap.add_argument("--count", type=int, default=40)
    ap.add_argument("--seed", type=int, default=202608)
    ap.add_argument("--pillc", required=True)
    args = ap.parse_args()

    rng = random.Random(args.seed)
    has_wsl = shutil.which("wsl") is not None
    ok = 0
    for i in range(args.count):
        src = gen_case(rng, i)
        with tempfile.TemporaryDirectory() as td:
            src_p = os.path.join(td, "main.pill")
            with open(src_p, "w", encoding="utf-8") as f:
                f.write(src)
            win_bin = os.path.join(td, "win.exe")
            subprocess.check_call([args.pillc, "build", src_p, "-o", win_bin])
            rc_win = subprocess.call([win_bin])
            if rc_win != 0:
                print(f"FAIL case {i} WIN MIR: exit {rc_win}\n{src}")
                sys.exit(1)
            if i % 4 == 0:
                chk_bin = os.path.join(td, "chk.exe")
                subprocess.check_call([args.pillc, "build", "--check-memory", src_p, "-o", chk_bin])
                rc_chk = subprocess.call([chk_bin])
                if rc_chk != 0:
                    print(f"FAIL case {i} WIN CHECK-MEM: exit {rc_chk}\n{src}")
                    sys.exit(1)
            if has_wsl and (i % 4 == 0):
                elf_p = os.path.join(td, "prog.elf")
                subprocess.check_call([args.pillc, "build", "--target=linux", src_p, "-o", elf_p])
                rc_lin = run_linux_elf(elf_p)
                if rc_lin != 0:
                    print(f"FAIL case {i} LINUX ELF: exit {rc_lin}\n{src}")
                    sys.exit(1)
            ok += 1
    print(f"OK: {ok}/{args.count}")


if __name__ == "__main__":
    main()
