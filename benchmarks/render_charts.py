"""Draw the README images from benchmarks/results/*.json, using headless Chrome or Edge.

    python benchmarks/render_charts.py

Refresh the data first with benchmarks/linux/run.ps1 -UpdateHtml and benchmarks/run.ps1 -Json.
"""
import html
import json
import os
import re
import shutil
import struct
import subprocess
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
OUT = HERE / "images"
WIDTH = 1000
NAMES = {"pill": "Pill", "blood": "Blood", "bloodwrap": "Blood (wrap)", "gcc": "GCC", "clang": "Clang",
         "go": "Go", "rust": "Rust"}
SUITE = {
    "fib": "naive recursion", "count_bytes": "count newlines", "arena_graph": "graph traversal",
    "mat_loop": "integer loops", "simd_dot": "dot product", "http_parse": "request parsing",
}
ALTERED = {
    "fib_xor": "fib with one extra ^ 1", "count_bytes_lt11": "count bytes below 11",
    "count_bytes_two": "count two byte values",
}
CSS = """
*{box-sizing:border-box;margin:0}
body{width:%dpx;background:#fff;color:#191919;font:14px/1.4 'Segoe UI',system-ui,sans-serif;padding:28px 30px 24px}
h1{font-size:22px;font-weight:600}
.sub{color:#666;margin:4px 0 20px}
h2{font-size:15px;font-weight:600;margin:22px 0 10px}
.grid{display:grid;gap:22px 34px}
.panel b{font-weight:600}.panel .d{color:#666;margin-left:6px;font-size:13px}
.head{border-bottom:1px solid #e7e7e7;padding-bottom:5px;margin-bottom:7px;white-space:nowrap}
.row{display:flex;align-items:center;height:21px}
.n{flex:none;color:#666;font-size:13px;white-space:nowrap}
.t{flex:1;border-left:1px solid #c2c2c2;height:21px;display:flex;align-items:center}
.f{height:13px;border-radius:0 4px 4px 0;background:#b9c1c9;min-width:2px}
.v{padding-left:7px;font-size:13px;color:#666;white-space:nowrap;font-variant-numeric:tabular-nums}
.pill .n,.pill .v{color:#191919;font-weight:600}.pill .f{background:#257de0}
.foot{color:#666;font-size:12px;margin-top:20px;border-top:1px solid #e7e7e7;padding-top:10px}
""" % WIDTH


def bars(rows, fmt, label_width=88):
    """rows: (label, value, is_pill). Bars start at zero and leave room for the value."""
    top = max(v for _, v, _ in rows)
    out = []
    for name, v, pill in rows:
        width = f"calc((100% - 74px) * {v / top:.4f})"
        out.append(f'<div class="row{" pill" if pill else ""}"><span class="n" style="width:{label_width}px">'
                   f'{html.escape(name)}</span><div class="t"><div class="f" style="width:{width}"></div>'
                   f'<span class="v">{html.escape(fmt(v))}</span></div></div>')
    return "".join(out)


def panel(title, desc, row, fmt):
    rows = [(NAMES[k], v, k == "pill") for k, v in sorted(row.items(), key=lambda kv: kv[1])]
    return (f'<div class="panel"><div class="head"><b>{title}</b><span class="d">{html.escape(desc)}</span></div>'
            f"{bars(rows, fmt)}</div>")


def grid(columns, panels):
    return f'<div class="grid" style="grid-template-columns:repeat({columns},minmax(0,1fr))">{"".join(panels)}</div>'


def page(title, sub, body, foot):
    return (f'<!doctype html><meta charset="utf-8"><style>{CSS}</style><h1>{html.escape(title)}</h1>'
            f'<p class="sub">{html.escape(sub)}</p>{body}<p class="foot">{html.escape(foot)}</p>')


def ms(v):
    return f"{v:.0f} ms" if v >= 100 else f"{v:.1f} ms"


def browser():
    found = [shutil.which(n) for n in ("google-chrome", "chromium", "chrome", "msedge")]
    for base in (os.environ.get("ProgramFiles", ""), os.environ.get("ProgramFiles(x86)", "")):
        found += [f"{base}/Google/Chrome/Application/chrome.exe", f"{base}/Microsoft/Edge/Application/msedge.exe"]
    for path in found:
        if path and Path(path).is_file():
            return path
    raise SystemExit("Chrome or Edge is needed to draw the images")


def shoot(exe, name, markup):
    with tempfile.TemporaryDirectory(prefix="pill_charts_", ignore_cleanup_errors=True) as d:
        src = Path(d) / "page.html"
        base = [exe, "--headless=new", "--disable-gpu", "--hide-scrollbars", f"--user-data-dir={d}/profile"]
        # First pass: let the page report its own height, so nothing is cut off.
        probe = "<script>document.title='H='+Math.ceil(document.documentElement.getBoundingClientRect().height)</script>"
        src.write_text(markup + probe, encoding="utf-8")
        dom = subprocess.run([*base, f"--window-size={WIDTH},600", "--dump-dom", src.as_uri()],
                             capture_output=True, text=True, encoding="utf-8", timeout=60).stdout
        height = int(re.search(r"<title>H=(\d+)", dom).group(1))
        src.write_text(markup, encoding="utf-8")
        target = OUT / name
        target.unlink(missing_ok=True)
        subprocess.run([*base, "--force-device-scale-factor=2", f"--window-size={WIDTH},{height}",
                        f"--screenshot={target}", src.as_uri()], capture_output=True, check=True, timeout=60)
        size = struct.unpack(">II", target.read_bytes()[16:24])
        print(f"{target.relative_to(HERE.parent)}  {size[0]}x{size[1]}")


def main():
    linux = json.loads((HERE / "results/linux.json").read_text(encoding="utf-8"))
    windows = json.loads((HERE / "results/windows.json").read_text(encoding="utf-8"))
    OUT.mkdir(exist_ok=True)
    exe = browser()

    t = linux["ms"]
    wins = sum(min(t[b], key=t[b].get) == "pill" for b in SUITE)
    beats = sum(t[b]["pill"] < t[b]["blood"] for b in SUITE)
    foot = f'{linux["versions"]} · Linux (WSL) · median of {linux["runs"]} runs, process startup included'
    shoot(exe, "linux-suite.png", page(
        f"Fastest on {wins} of {len(SUITE)} benchmarks, ahead of Blood's default build on {beats}",
        "Run time, shorter is faster. Blood (wrap) is Blood without overflow checks. GCC and Clang use -O3 -march=native.",
        grid(2, [panel(b, d, t[b], ms) for b, d in SUITE.items()]),
        foot + " · Pill's simd_dot uses AVX2 intrinsics, the others plain loops"))

    p = linux["probes"]
    ratio = {b: p[b]["pill"] / min(p[b]["gcc"], p[b]["clang"]) for b in p}
    rows = [(b + (" *" if b in linux["wrong"] else ""), ratio[b], True) for b in sorted(ratio, key=ratio.get)]
    slower = sum(r > 1 for r in ratio.values())
    note = f' · * Pill\'s answer for {", ".join(linux["wrong"])} is currently wrong' if linux["wrong"] else ""
    shoot(exe, "linux-gaps.png", page(
        "Where Pill still has work to do",
        "The suite above includes programs Pill was tuned on. These show how it does outside them.",
        "<h2>Suite programs, slightly altered</h2>" + grid(3, [panel(b, d, t[b], ms) for b, d in ALTERED.items()])
        + f"<h2>Programs Pill was not tuned on: slower than C on {slower} of {len(ratio)}</h2>"
        '<p class="sub" style="margin:0 0 8px">Pill\'s run time as a multiple of the faster of GCC and Clang</p>'
        + bars(rows, lambda v: f"{v:.1f}×"), foot + note))

    w = windows["ms"]
    four = list(w)
    shoot(exe, "windows.png", page(
        "Compile and run time against Go and Rust",
        "Shorter is faster. Compile time is one full build of the program. Rust uses rustc -O.",
        "<h2>Compile time</h2>" + grid(4, [panel(b, "", w[b]["compile"], ms) for b in four])
        + "<h2>Run time</h2>" + grid(4, [panel(b, "", w[b]["run"], ms) for b in four]),
        f'{windows["versions"].replace(" - ", " · ")} · Windows x64 · median of 5 builds and 15 runs · binaries: '
        f'Pill {max(w[b]["bytes"]["pill"] for b in four) / 1000:.1f} KB or less, '
        f'Rust about {w[four[0]]["bytes"]["rust"] / 1000:.0f} KB, Go about {w[four[0]]["bytes"]["go"] / 1e6:.1f} MB'))


if __name__ == "__main__":
    main()
