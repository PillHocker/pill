#!/usr/bin/env python3
"""Differential fuzzer for Stage 3 RFC 8259 JSON parser & serializer (`std.json`).

Compares `std.json.json_parse` acceptance/rejection and round-trip canonical validity
against Python's `json.loads(..., strict=True, parse_constant=...)` across randomized
valid and adversarial malformed inputs on Windows MIR, Windows --check-memory, and Linux ELF64.
"""
import argparse
import json
import os
import pathlib
import random
import shutil
import subprocess
import sys
import tempfile


def py_valid_rfc8259(s: str) -> bool:
    def reject_const(_c):
        raise ValueError("non-standard constant")
    try:
        val = json.loads(s, strict=True, parse_constant=reject_const)
        # Python's json.loads accepts lone UTF-16 surrogates; strict UTF-8 rejects them.
        json.dumps(val, ensure_ascii=False).encode("utf-8", errors="strict")
        return True
    except Exception:
        return False


def rand_json(rng: random.Random, depth: int):
    if depth >= 3:
        kind = rng.choice(["null", "bool", "int", "float", "str"])
    else:
        kind = rng.choice(["null", "bool", "int", "float", "str", "arr", "obj"])
    if kind == "null":
        return None
    if kind == "bool":
        return rng.choice([True, False])
    if kind == "int":
        return rng.choice([0, -1, 1, 42, -999999, 2147483647, -2147483648, 1234567890123])
    if kind == "float":
        return rng.choice([0.5, -3.25, 1.125, 12.75])
    if kind == "str":
        return rng.choice(["", "hello", "a\"b\\c", "line1\nline2\t!", "emoji:\U0001F600", "café", "ctrl:\x07"])
    if kind == "arr":
        return [rand_json(rng, depth + 1) for _ in range(rng.randint(0, 4))]
    return {
        f"k{i}": rand_json(rng, depth + 1)
        for i in range(rng.randint(0, 4))
    }


def pill_bytes_expr(name: str, data: bytes) -> str:
    if not data:
        return f"    var {name}_a: [u8; 1] = [0]\n    let {name} = {name}_a[0..0]"
    items = ", ".join(str(x) for x in data)
    return f"    var {name}_a: [u8; {len(data)}] = [{items}]\n    let {name} = {name}_a[0..{len(data)}]"


def make_case(rng: random.Random, idx: int):
    if idx % 3 == 0:
        # Adversarial malformed JSON inputs
        bad_list = [
            b"",
            b"01",
            b"-01",
            b"+1",
            b"1.",
            b".5",
            b"1e",
            b"1e+",
            b"[1, 2,]",
            b'{"a": 1,}',
            b'{"a" 1}',
            b"{a: 1}",
            b'"raw\nnewline"',
            b'"bad\\xesc"',
            b'"\\uD800"',
            b'"\\uDC00"',
            b'"\\uD800\\u0041"',
            b"true false",
            b"NaN",
            b"Infinity",
            b"[" * 130 + b"]" * 130,
            b"\xff\xfe",
            b'{"a": "unterminated}',
        ]
        raw = bad_list[idx % len(bad_list)]
        want_ok = False
    elif idx % 3 == 1:
        obj = rand_json(rng, 0)
        ensure_ascii = (idx % 2 == 0)
        raw = json.dumps(obj, ensure_ascii=ensure_ascii).encode("utf-8")
        want_ok = True
    else:
        # Random byte mutation of a valid document; judge strictly by Python json.loads
        base = json.dumps(rand_json(rng, 0), ensure_ascii=True).encode("utf-8")
        b = bytearray(base)
        if b:
            pos = rng.randrange(0, len(b))
            b[pos] = rng.choice([ord(","), ord("}"), ord("]"), ord(":"), ord('"'), ord("0"), ord("e"), 0x05, 0xFF])
        raw = bytes(b)
        try:
            want_ok = py_valid_rfc8259(raw.decode("utf-8", errors="strict"))
        except UnicodeDecodeError:
            want_ok = False

    want_str = "true" if want_ok else "false"
    return raw, want_ok, f"""import std.json {{ * }}

fn main() -> i32 {{
{pill_bytes_expr("inp", raw)}
    match json_parse(inp) {{
        Ok(doc) => {{
            if not {want_str} {{ return 1 }}
            let out = json_stringify(doc)
            match json_parse(out.as_bytes()) {{
                Ok(_doc2) => {{ return 0 }},
                Err(_e2) => {{ return 2 }},
            }}
        }},
        Err(_e) => {{
            if {want_str} {{ return 3 }}
            return 0
        }},
    }}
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
    ap.add_argument("--count", type=int, default=50)
    ap.add_argument("--seed", type=int, default=202609)
    ap.add_argument("--pillc", required=True)
    args = ap.parse_args()

    rng = random.Random(args.seed)
    has_wsl = shutil.which("wsl") is not None
    ok = 0
    for i in range(args.count):
        raw, want_ok, src = make_case(rng, i)
        with tempfile.TemporaryDirectory() as td:
            src_p = os.path.join(td, "main.pill")
            with open(src_p, "w", encoding="utf-8") as f:
                f.write(src)
            win_bin = os.path.join(td, "win.exe")
            subprocess.check_call([args.pillc, "build", src_p, "-o", win_bin])
            rc_win = subprocess.call([win_bin])
            if rc_win != 0:
                print(f"FAIL case {i} WIN MIR (want_ok={want_ok}, raw={raw!r}): exit {rc_win}")
                sys.exit(1)
            if i % 5 == 0:
                chk_bin = os.path.join(td, "chk.exe")
                subprocess.check_call([args.pillc, "build", "--check-memory", src_p, "-o", chk_bin])
                rc_chk = subprocess.call([chk_bin])
                if rc_chk != 0:
                    print(f"FAIL case {i} WIN CHECK-MEM (want_ok={want_ok}, raw={raw!r}): exit {rc_chk}")
                    sys.exit(1)
            if has_wsl and (i % 5 == 0):
                elf_p = os.path.join(td, "prog.elf")
                subprocess.check_call([args.pillc, "build", "--target=linux", src_p, "-o", elf_p])
                rc_lin = run_linux_elf(elf_p)
                if rc_lin != 0:
                    print(f"FAIL case {i} LINUX ELF (want_ok={want_ok}, raw={raw!r}): exit {rc_lin}")
                    sys.exit(1)
            ok += 1
    print(f"OK: {ok}/{args.count}")


if __name__ == "__main__":
    main()
