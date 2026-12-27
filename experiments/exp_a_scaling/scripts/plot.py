#!/usr/bin/env python3
"""Generate all 7 Experiment A visualizations as pure-stdlib SVG/HTML rendered to PNG via headless Chrome/Edge."""
import html
import json
import math
import os
import re
import shutil
import struct
import subprocess
import tempfile
from pathlib import Path

EXP_DIR = Path(__file__).resolve().parent.parent
RESULTS_DIR = EXP_DIR / "results"
PLOTS_DIR = EXP_DIR / "plots"

LANGS = ["pill", "gcc", "clang", "cpp", "rust", "go"]
LANG_NAMES = {
    "pill": "Pill",
    "gcc": "GCC (C)",
    "clang": "Clang (C)",
    "cpp": "G++ (C++)",
    "rust": "Rust",
    "go": "Go",
}
LANG_COLORS = {
    "pill": "#0f766e",
    "gcc": "#1d4ed8",
    "clang": "#7c3aed",
    "cpp": "#be123c",
    "rust": "#ea580c",
    "go": "#475569",
}
LANG_WIDTHS = {
    "pill": 2.4,
    "gcc": 1.7,
    "clang": 1.7,
    "cpp": 1.7,
    "rust": 1.7,
    "go": 1.7,
}

WORKLOADS = [
    "count_bytes",
    "arena_graph",
    "mat_loop",
    "simd_dot",
    "http_parse",
    "qsort",
    "nbody",
    "matmul",
]
WL_TITLES = {
    "count_bytes": "count_bytes (O(n), 4 MiB x 32 base)",
    "arena_graph": "arena_graph (O(n), 16k nodes base)",
    "mat_loop": "mat_loop (O(n), 200x256x256 base)",
    "simd_dot": "simd_dot (O(n), 16k i32 x 2000 base)",
    "http_parse": "http_parse (O(n), 500k reqs base)",
    "qsort": "qsort (O(n log n), 1M i64 base)",
    "nbody": "nbody (O(n^2), 32 bodies base)",
    "matmul": "matmul (O(N^3) = O(s^1.5), 128x128 base)",
}

# Approximate cache boundaries in nominal scale factor (based on working-set bytes).
CACHE_MARKERS = {
    "count_bytes": [(4.0, "L3 16M")],
    "arena_graph": [(1.0, "L2 512K"), (32.0, "L3 16M")],
    "simd_dot": [(4.0, "L2 512K")],
    "qsort": [(2.0, "L3 16M")],
}

SCALES_ALL = [1.0, 1.5, 2.0, 3.0, 4.0, 6.0, 8.0, 16.0, 32.0]
SCALE_LABELS = {1.0: "1x", 1.5: "1.5x", 2.0: "2x", 3.0: "3x", 4.0: "4x", 6.0: "6x", 8.0: "8x", 16.0: "16x", 32.0: "32x"}


def find_browser() -> str:
    candidates = [
        shutil.which("google-chrome"),
        shutil.which("chromium"),
        shutil.which("chromium-browser"),
        r"C:\Program Files\Google\Chrome\Application\chrome.exe",
        r"C:\Program Files (x86)\Google\Chrome\Application\chrome.exe",
        r"C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe",
        r"C:\Program Files\Microsoft\Edge\Application\msedge.exe",
    ]
    for c in candidates:
        if c and Path(c).exists():
            return c
    raise SystemExit("Headless Chrome or Edge not found.")


def render_png(exe: str, html_doc: str, out_path: Path, width: int = 1280):
    with tempfile.TemporaryDirectory(prefix="pill_plot_") as d:
        src = Path(d) / "page.html"
        base = [exe, "--headless=new", "--disable-gpu", "--hide-scrollbars", f"--user-data-dir={d}/profile"]
        probe = "<script>document.title='H='+Math.ceil(document.documentElement.getBoundingClientRect().height)</script>"
        src.write_text(html_doc + probe, encoding="utf-8", newline="\n")
        dom = subprocess.run(
            [*base, f"--window-size={width},800", "--dump-dom", src.as_uri()],
            capture_output=True, text=True, encoding="utf-8", timeout=90
        ).stdout
        m = re.search(r"<title>H=(\d+)", dom)
        if not m:
            raise RuntimeError(f"Failed to measure rendered height for {out_path.name}")
        height = int(m.group(1))
        src.write_text(html_doc, encoding="utf-8", newline="\n")
        out_path.unlink(missing_ok=True)
        subprocess.run(
            [*base, "--force-device-scale-factor=2", f"--window-size={width},{height}",
             f"--screenshot={out_path}", src.as_uri()],
            capture_output=True, check=True, timeout=90
        )
        w, h = struct.unpack(">II", out_path.read_bytes()[16:24])
        print(f"wrote {out_path.name} ({w}x{h})")


def base_css(width: int = 1280) -> str:
    return f"""
*{{box-sizing:border-box;margin:0;padding:0}}
body{{
  width:{width}px;background:#ffffff;color:#0f172a;
  font:13px/1.4 'Segoe UI',system-ui,-apple-system,sans-serif;
  padding:24px 28px 20px;
}}
h1{{font-size:21px;font-weight:750;letter-spacing:-0.02em;color:#0f172a;margin-bottom:4px}}
.sub{{font-size:12.5px;color:#475569;margin-bottom:12px}}
.legend{{display:flex;flex-wrap:wrap;gap:14px;align-items:center;margin:0 0 14px;padding:8px 12px;background:#f8fafc;border:1px solid #e2e8f0;border-radius:8px;font-size:11.5px;color:#334155}}
.leg-item{{display:inline-flex;align-items:center;gap:6px;font-weight:600}}
.leg-sep{{width:1px;height:14px;background:#cbd5e1;margin:0 2px}}
.grid-2{{display:grid;grid-template-columns:1fr 1fr;gap:14px}}
.grid-4{{display:grid;grid-template-columns:1fr 1fr;gap:14px}}
.card{{border:1px solid #e2e8f0;border-radius:9px;padding:10px 12px 8px;background:#fff}}
.card-title{{font-size:12.5px;font-weight:700;color:#0f172a;margin-bottom:2px}}
.card-sub{{font-size:10.5px;color:#64748b;margin-bottom:4px}}
.foot{{margin-top:12px;font-size:10.5px;color:#64748b;border-top:1px solid #e2e8f0;padding-top:8px}}
table.hm{{width:100%;border-collapse:collapse;font-size:11.5px;font-variant-numeric:tabular-nums}}
table.hm th,table.hm td{{border:1px solid #e2e8f0;padding:5px 7px;text-align:center}}
table.hm th{{background:#f8fafc;font-weight:700;color:#334155}}
table.hm td.wl{{text-align:left;font-weight:600;color:#0f172a;background:#f8fafc}}
"""


def page_html(title: str, subtitle: str, legend_html: str, body_html: str, foot: str, width: int = 1280) -> str:
    return (
        f"<!doctype html><html><head><meta charset='utf-8'><style>{base_css(width)}</style></head><body>"
        f"<h1>{html.escape(title)}</h1>"
        f"<div class='sub'>{html.escape(subtitle)}</div>"
        f"{legend_html}{body_html}"
        f"<div class='foot'>{html.escape(foot)}</div>"
        f"</body></html>"
    )


def lang_legend(langs=LANGS, extra_markers: list[str] | None = None) -> str:
    items = []
    for l in langs:
        c = LANG_COLORS[l]
        sw = LANG_WIDTHS[l]
        items.append(
            f"<span class='leg-item'><svg width='22' height='12'>"
            f"<line x1='0' y1='6' x2='22' y2='6' stroke='{c}' stroke-width='{sw}'/>"
            f"<circle cx='11' cy='6' r='3' fill='{c}'/></svg>{html.escape(LANG_NAMES[l])}</span>"
        )
    if extra_markers:
        items.append("<span class='leg-sep'></span>")
        items.extend(extra_markers)
    return "<div class='legend'>" + "".join(items) + "</div>"


MARKER_MEASURED = (
    "<span class='leg-item'><svg width='22' height='12'>"
    "<line x1='0' y1='6' x2='22' y2='6' stroke='#334155' stroke-width='1.8'/>"
    "<circle cx='11' cy='6' r='3.2' fill='#334155'/></svg>Measured</span>"
)
MARKER_INTERP = (
    "<span class='leg-item'><svg width='22' height='12'>"
    "<line x1='0' y1='6' x2='22' y2='6' stroke='#334155' stroke-width='1.6' stroke-dasharray='4,2'/>"
    "<polygon points='11,2 15,6 11,10 7,6' fill='#fff' stroke='#334155' stroke-width='1.5'/></svg>Interpolated estimate</span>"
)
MARKER_EXTRAP = (
    "<span class='leg-item'><svg width='22' height='12'>"
    "<line x1='0' y1='6' x2='22' y2='6' stroke='#334155' stroke-width='1.6' stroke-dasharray='2,2'/>"
    "<polygon points='11,2 15,10 7,10' fill='#fff' stroke='#334155' stroke-width='1.5'/></svg>Extrapolated prediction</span>"
)
MARKER_ACTUAL_HELD = (
    "<span class='leg-item'><svg width='22' height='12'>"
    "<rect x='7.5' y='2.5' width='7' height='7' fill='#334155'/></svg>Measured (withheld actual)</span>"
)


def nice_log_ticks(vmin: float, vmax: float) -> list[float]:
    if vmin <= 0 or vmax <= 0:
        return []
    lo = math.floor(math.log10(vmin))
    hi = math.ceil(math.log10(vmax))
    ticks = []
    for e in range(lo, hi + 1):
        for mult in (1, 2, 5):
            v = mult * (10 ** e)
            if vmin * 0.99 <= v <= vmax * 1.01:
                ticks.append(v)
    if len(ticks) > 7:
        ticks = [10 ** e for e in range(lo, hi + 1) if vmin * 0.99 <= 10 ** e <= vmax * 1.01]
    if not ticks:
        ticks = [vmin, vmax]
    return ticks


def nice_lin_ticks(vmin: float, vmax: float, count: int = 5) -> list[float]:
    if vmax <= vmin:
        return [vmin]
    span = vmax - vmin
    raw = span / max(1, count - 1)
    mag = 10 ** math.floor(math.log10(raw))
    for mult in (1, 2, 2.5, 5, 10):
        step = mult * mag
        if span / step <= count + 1:
            break
    start = math.floor(vmin / step) * step
    ticks = []
    v = start
    while v <= vmax + step * 0.01:
        if v >= vmin - step * 0.01:
            ticks.append(v)
        v += step
    return ticks


def fmt_num(v: float) -> str:
    av = abs(v)
    if av == 0:
        return "0"
    if av >= 1000:
        return f"{v:.0f}"
    if av >= 100:
        return f"{v:.0f}"
    if av >= 10:
        return f"{v:.1f}"
    if av >= 1:
        return f"{v:.2f}"
    if av >= 0.01:
        return f"{v:.3f}"
    return f"{v:.2e}"


def draw_diamond(cx: float, cy: float, r: float, color: str, filled: bool = False) -> str:
    pts = f"{cx:.1f},{cy-r:.1f} {cx+r:.1f},{cy:.1f} {cx:.1f},{cy+r:.1f} {cx-r:.1f},{cy:.1f}"
    fill = color if filled else "#ffffff"
    return f"<polygon points='{pts}' fill='{fill}' stroke='{color}' stroke-width='1.5'/>"


def draw_triangle(cx: float, cy: float, r: float, color: str, filled: bool = False) -> str:
    pts = f"{cx:.1f},{cy-r:.1f} {cx+r:.1f},{cy+r:.1f} {cx-r:.1f},{cy+r:.1f}"
    fill = color if filled else "#ffffff"
    return f"<polygon points='{pts}' fill='{fill}' stroke='{color}' stroke-width='1.5'/>"


def make_svg_panel(
    width: int,
    height: int,
    x_ticks: list[tuple[float, str]],
    y_range: tuple[float, float],
    x_range: tuple[float, float],
    y_log: bool,
    x_log: bool,
    y_label: str,
    elements_fn,
    y_ticks_custom: list[float] | None = None,
) -> str:
    pl, pr, pt, pb = 54, 14, 12, 26
    pw = width - pl - pr
    ph = height - pt - pb

    def sx(x: float) -> float:
        if x_log:
            lo, hi = math.log(x_range[0]), math.log(x_range[1])
            return pl + (math.log(x) - lo) / (hi - lo) * pw
        return pl + (x - x_range[0]) / (x_range[1] - x_range[0]) * pw

    def sy(y: float) -> float:
        if y_log:
            lo, hi = math.log(y_range[0]), math.log(y_range[1])
            return pt + ph - (math.log(y) - lo) / (hi - lo) * ph
        return pt + ph - (y - y_range[0]) / (y_range[1] - y_range[0]) * ph

    parts = [f"<svg width='{width}' height='{height}' viewBox='0 0 {width} {height}' xmlns='http://www.w3.org/2000/svg'>"]
    parts.append(f"<rect x='{pl}' y='{pt}' width='{pw}' height='{ph}' fill='#fcfdff' stroke='#e2e8f0' stroke-width='1'/>")

    # Grid & Y ticks.
    yt = y_ticks_custom if y_ticks_custom is not None else (nice_log_ticks(*y_range) if y_log else nice_lin_ticks(*y_range))
    for v in yt:
        if y_range[0] * 0.99 <= v <= y_range[1] * 1.01:
            yy = sy(v)
            parts.append(f"<line x1='{pl}' y1='{yy:.1f}' x2='{pl+pw}' y2='{yy:.1f}' stroke='#e2e8f0' stroke-width='0.8'/>")
            parts.append(f"<text x='{pl-5}' y='{yy+3.2:.1f}' text-anchor='end' font-size='9.2' fill='#475569'>{html.escape(fmt_num(v))}</text>")

    # X ticks.
    for xv, xlbl in x_ticks:
        if x_range[0] * 0.99 <= xv <= x_range[1] * 1.01:
            xx = sx(xv)
            parts.append(f"<line x1='{xx:.1f}' y1='{pt}' x2='{xx:.1f}' y2='{pt+ph}' stroke='#f1f5f9' stroke-width='0.8'/>")
            parts.append(f"<text x='{xx:.1f}' y='{pt+ph+13:.1f}' text-anchor='middle' font-size='9' fill='#475569'>{html.escape(xlbl)}</text>")

    # Y axis label.
    parts.append(
        f"<text x='12' y='{pt+ph/2:.1f}' transform='rotate(-90 12 {pt+ph/2:.1f})' "
        f"text-anchor='middle' font-size='9.5' fill='#64748b' font-weight='600'>{html.escape(y_label)}</text>"
    )

    parts.extend(elements_fn(sx, sy, pl, pt, pw, ph))
    parts.append("</svg>")
    return "".join(parts)


def plot_01_runtime_vs_size(summary: dict, exe: str):
    cards = []
    xt = [(s, SCALE_LABELS[s]) for s in SCALES_ALL]
    for wl in WORKLOADS:
        series = summary["workloads"][wl]["series"]
        ys = []
        for pt in series:
            for l in LANGS:
                d = pt["languages"][l]["steady_kernel_ms"]
                if d["median"] and d["median"] > 0:
                    ys.append(d["ci95_lo"] or d["median"])
                    ys.append(d["ci95_hi"] or d["median"])
        y_lo = min(ys) * 0.80
        y_hi = max(ys) * 1.25

        def elems(sx, sy, pl, pt, pw, ph, series=series, wl=wl):
            out = []
            for mx, mlbl in CACHE_MARKERS.get(wl, []):
                xx = sx(mx)
                out.append(f"<line x1='{xx:.1f}' y1='{pt}' x2='{xx:.1f}' y2='{pt+ph}' stroke='#94a3b8' stroke-width='1' stroke-dasharray='3,3'/>")
                if mx >= 16.0:
                    out.append(f"<text x='{xx-3:.1f}' y='{pt+10:.1f}' text-anchor='end' font-size='8.5' fill='#64748b'>{html.escape(mlbl)}</text>")
                else:
                    out.append(f"<text x='{xx+3:.1f}' y='{pt+10:.1f}' font-size='8.5' fill='#64748b'>{html.escape(mlbl)}</text>")
            for l in reversed(LANGS):
                c = LANG_COLORS[l]
                sw = LANG_WIDTHS[l]
                pts_xy = []
                for p in series:
                    d = p["languages"][l]["steady_kernel_ms"]
                    if d["median"] and d["median"] > 0:
                        xx = sx(p["scale_nominal"])
                        yy = sy(d["median"])
                        pts_xy.append((xx, yy, d["ci95_lo"], d["ci95_hi"]))
                if len(pts_xy) >= 2:
                    dstr = " ".join(f"{x:.1f},{y:.1f}" for x, y, _, _ in pts_xy)
                    out.append(f"<polyline points='{dstr}' fill='none' stroke='{c}' stroke-width='{sw}'/>")
                for x, y, lo, hi in pts_xy:
                    if lo and hi and lo > 0 and hi > 0:
                        out.append(f"<line x1='{x:.1f}' y1='{sy(lo):.1f}' x2='{x:.1f}' y2='{sy(hi):.1f}' stroke='{c}' stroke-width='1' opacity='0.55'/>")
                    out.append(f"<circle cx='{x:.1f}' cy='{y:.1f}' r='2.8' fill='{c}'/>")
            return out

        svg = make_svg_panel(586, 212, xt, (y_lo, y_hi), (0.9, 35.5), True, True, "kernel ms (log)", elems)
        cards.append(f"<div class='card'><div class='card-title'>{html.escape(WL_TITLES[wl])}</div>{svg}</div>")

    env = summary["environment"]
    doc = page_html(
        "01. Measured Steady-State Kernel Runtime vs Input Size (1x to 32x)",
        "All 9 measured scales (1x, 1.5x, 2x, 3x, 4x, 6x, 8x, 16x, 32x). Log-log axes with order-statistic 95% CI whiskers. Shorter is faster.",
        lang_legend(extra_markers=[MARKER_MEASURED]),
        f"<div class='grid-2'>{''.join(cards)}</div>",
        f"Linux x86-64 (WSL2) | {env['cpu_model']} | L1d {env['cpu_topology'].get('L1d cache','?')} | L2 {env['cpu_topology'].get('L2 cache','?')} | L3 {env['cpu_topology'].get('L3 cache','?')} | All points measured",
    )
    render_png(exe, doc, PLOTS_DIR / "01_runtime_vs_size.png")


def plot_02_normalized_runtime(summary: dict, exe: str):
    cards = []
    xt = [(s, SCALE_LABELS[s]) for s in SCALES_ALL]
    for wl in WORKLOADS:
        series = summary["workloads"][wl]["series"]
        ulabel = summary["workloads"][wl]["unit_label"]
        ys = [
            p["languages"][l]["norm_ns_per_unit"]
            for p in series for l in LANGS
            if p["languages"][l]["norm_ns_per_unit"] is not None and p["languages"][l]["norm_ns_per_unit"] > 0
        ]
        y_lo = min(ys) * 0.78
        y_hi = max(ys) * 1.22
        use_log_y = (y_hi / y_lo) > 6.0
        if not use_log_y:
            y_lo = max(0.0, min(ys) * 0.85)

        def elems(sx, sy, pl, pt, pw, ph, series=series, wl=wl):
            out = []
            for mx, mlbl in CACHE_MARKERS.get(wl, []):
                xx = sx(mx)
                out.append(f"<line x1='{xx:.1f}' y1='{pt}' x2='{xx:.1f}' y2='{pt+ph}' stroke='#94a3b8' stroke-width='1' stroke-dasharray='3,3'/>")
                if mx >= 16.0:
                    out.append(f"<text x='{xx-3:.1f}' y='{pt+10:.1f}' text-anchor='end' font-size='8.5' fill='#64748b'>{html.escape(mlbl)}</text>")
                else:
                    out.append(f"<text x='{xx+3:.1f}' y='{pt+10:.1f}' font-size='8.5' fill='#64748b'>{html.escape(mlbl)}</text>")
            for l in reversed(LANGS):
                c = LANG_COLORS[l]
                sw = LANG_WIDTHS[l]
                pts_xy = [
                    (sx(p["scale_nominal"]), sy(p["languages"][l]["norm_ns_per_unit"]))
                    for p in series
                    if p["languages"][l]["norm_ns_per_unit"] is not None and p["languages"][l]["norm_ns_per_unit"] > 0
                ]
                if len(pts_xy) >= 2:
                    dstr = " ".join(f"{x:.1f},{y:.1f}" for x, y in pts_xy)
                    out.append(f"<polyline points='{dstr}' fill='none' stroke='{c}' stroke-width='{sw}'/>")
                for x, y in pts_xy:
                    out.append(f"<circle cx='{x:.1f}' cy='{y:.1f}' r='2.8' fill='{c}'/>")
            return out

        ylabel = f"ns/{ulabel}" + (" (log)" if use_log_y else "")
        svg = make_svg_panel(586, 212, xt, (y_lo, y_hi), (0.9, 35.5), use_log_y, True, ylabel, elems)
        cards.append(f"<div class='card'><div class='card-title'>{html.escape(WL_TITLES[wl])}</div><div class='card-sub'>Flat line = exact theoretical scaling; rising line = cache/memory/branch penalty</div>{svg}</div>")

    env = summary["environment"]
    doc = page_html(
        "02. Normalized Execution Time per Theoretical Work Unit",
        "Steady-state kernel time divided by theoretical work (ns/byte, ns/hop, ns/iter, ns/(n log2 n), ns/pair-step, ns/MAD). Flat = matches complexity model.",
        lang_legend(extra_markers=[MARKER_MEASURED]),
        f"<div class='grid-2'>{''.join(cards)}</div>",
        f"Linux x86-64 (WSL2) | {env['cpu_model']} | All points measured",
    )
    render_png(exe, doc, PLOTS_DIR / "02_normalized_runtime.png")


def plot_03_relative_speedup(summary: dict, frozen: dict, exe: str):
    cards = []
    comps = [l for l in LANGS if l != "pill"]
    xt = [(s, SCALE_LABELS[s]) for s in SCALES_ALL]
    for wl in WORKLOADS:
        series = summary["workloads"][wl]["series"]
        sp_pred = frozen["derived_speedups_other_over_pill"][wl]["steady_kernel_ms"]
        ys = [1.0]
        for p in series:
            for c_l in comps:
                r = p["speedup_steady_other_over_pill"][c_l]["ratio"]
                if r and r > 0:
                    ys.append(r)
        for sl, info in sp_pred.items():
            for c_l in comps:
                r = info["selected_other_over_pill"][c_l]
                if r and r > 0:
                    ys.append(r)
        y_lo = min(ys) * 0.78
        y_hi = max(ys) * 1.25

        def elems(sx, sy, pl, pt, pw, ph, series=series, sp_pred=sp_pred):
            out = []
            # Parity line (1.0x) and subtle tint above 1.0x (Pill faster).
            y1 = sy(1.0)
            if pt < y1 < pt + ph:
                out.append(f"<rect x='{pl}' y='{pt}' width='{pw}' height='{y1-pt:.1f}' fill='#ecfdf5' opacity='0.55'/>")
                out.append(f"<line x1='{pl}' y1='{y1:.1f}' x2='{pl+pw}' y2='{y1:.1f}' stroke='#0f172a' stroke-width='1.1' stroke-dasharray='5,3'/>")
                out.append(f"<text x='{pl+4}' y='{y1-3:.1f}' font-size='8.5' fill='#0f766e' font-weight='700'>Pill faster (&gt;1x)</text>")
                out.append(f"<text x='{pl+4}' y='{y1+10:.1f}' font-size='8.5' fill='#be123c' font-weight='700'>Pill slower (&lt;1x)</text>")
            for c_l in comps:
                col = LANG_COLORS[c_l]
                m_pts = [
                    (sx(p["scale_nominal"]), sy(p["speedup_steady_other_over_pill"][c_l]["ratio"]))
                    for p in series if p["speedup_steady_other_over_pill"][c_l]["ratio"]
                ]
                if len(m_pts) >= 2:
                    out.append(f"<polyline points='{' '.join(f'{x:.1f},{y:.1f}' for x, y in m_pts)}' fill='none' stroke='{col}' stroke-width='1.6'/>")
                for x, y in m_pts:
                    out.append(f"<circle cx='{x:.1f}' cy='{y:.1f}' r='2.5' fill='{col}'/>")
                # Overlay derived predictions from frozen independent time models.
                for sl, s_nom, kind in (("1.5x", 1.5, "interp"), ("3x", 3.0, "interp"), ("6x", 6.0, "interp"), ("16x", 16.0, "extrap"), ("32x", 32.0, "extrap")):
                    r = sp_pred[sl]["selected_other_over_pill"][c_l]
                    if r and r > 0:
                        if kind == "interp":
                            out.append(draw_diamond(sx(s_nom), sy(r), 3.3, col, False))
                        else:
                            out.append(draw_triangle(sx(s_nom), sy(r), 3.5, col, False))
            return out

        svg = make_svg_panel(586, 212, xt, (y_lo, y_hi), (0.9, 35.5), True, True, "Competitor / Pill (log)", elems)
        cards.append(f"<div class='card'><div class='card-title'>{html.escape(WL_TITLES[wl])}</div>{svg}</div>")

    env = summary["environment"]
    doc = page_html(
        "03. Relative Speedup Curves (Competitor / Pill, Steady-State Kernel)",
        "Values >1.0x mean Pill is faster than the competitor; <1.0x mean Pill is slower. Hollow markers are predictions derived from independent per-language time models.",
        lang_legend(comps, [MARKER_MEASURED, MARKER_INTERP, MARKER_EXTRAP]),
        f"<div class='grid-2'>{''.join(cards)}</div>",
        f"Linux x86-64 (WSL2) | {env['cpu_model']} | Measured curves use solid lines; hollow diamonds/triangles are frozen predictions (selected_model)",
    )
    render_png(exe, doc, PLOTS_DIR / "03_relative_speedup.png")


def parity_scatter_svg(points: list[tuple[float, float, str, str]], width: int, height: int, title: str, marker_kind: str) -> str:
    vals = [v for p, a, _, _ in points for v in (p, a) if p > 0 and a > 0]
    lo = min(vals) * 0.7
    hi = max(vals) * 1.4
    ticks = nice_log_ticks(lo, hi)

    def elems(sx, sy, pl, pt, pw, ph):
        out = []
        # +/-10% and +/-25% bands in log space.
        x0, x1 = lo, hi
        band25 = f"{sx(x0):.1f},{sy(x0*1.25):.1f} {sx(x1):.1f},{sy(x1*1.25):.1f} {sx(x1):.1f},{sy(x1*0.75):.1f} {sx(x0):.1f},{sy(x0*0.75):.1f}"
        band10 = f"{sx(x0):.1f},{sy(x0*1.10):.1f} {sx(x1):.1f},{sy(x1*1.10):.1f} {sx(x1):.1f},{sy(x1*0.90):.1f} {sx(x0):.1f},{sy(x0*0.90):.1f}"
        out.append(f"<polygon points='{band25}' fill='#fef3c7' opacity='0.55'/>")
        out.append(f"<polygon points='{band10}' fill='#dcfce7' opacity='0.65'/>")
        out.append(f"<line x1='{sx(x0):.1f}' y1='{sy(x0):.1f}' x2='{sx(x1):.1f}' y2='{sy(x1):.1f}' stroke='#0f172a' stroke-width='1.1' stroke-dasharray='4,3'/>")
        for pred, act, lang, _ in points:
            if pred <= 0 or act <= 0:
                continue
            col = LANG_COLORS[lang]
            xx = sx(act)
            yy = sy(pred)
            if marker_kind == "diamond":
                out.append(draw_diamond(xx, yy, 3.2, col, False))
            else:
                out.append(draw_triangle(xx, yy, 3.4, col, False))
        out.append(f"<text x='{pl+pw/2:.1f}' y='{pt+ph+23:.1f}' text-anchor='middle' font-size='9.5' fill='#475569' font-weight='600'>Measured actual runtime (ms, log)</text>")
        out.append(f"<text x='{pl+8:.1f}' y='{pt+14:.1f}' font-size='9' fill='#475569'>{html.escape(title)} (green=+/-10%, yellow=+/-25%)</text>")
        return out

    xt = [(v, fmt_num(v)) for v in ticks]
    return make_svg_panel(width, height + 10, xt, (lo, hi), (lo, hi), True, True, "Predicted ms (log)", elems, y_ticks_custom=ticks)


def plot_04_interpolation(summary: dict, frozen: dict, exe: str):
    focus_langs = ["pill", "gcc", "go"]
    xt = [(s, SCALE_LABELS[s]) for s in (1.0, 1.5, 2.0, 3.0, 4.0, 6.0, 8.0)]
    cards = []
    for wl in WORKLOADS:
        series = {p["scale_label"]: p for p in summary["workloads"][wl]["series"]}
        ys = []
        for sl in ("1x", "1.5x", "2x", "3x", "4x", "6x", "8x"):
            for l in focus_langs:
                m = series[sl]["languages"][l]["steady_kernel_ms"]["median"]
                if m and m > 0:
                    ys.append(m)
        for sl in ("1.5x", "3x", "6x"):
            for l in focus_langs:
                pr = frozen["predictions"][wl]["steady_kernel_ms"][l][sl]["selected_pred_ms"]
                if pr and pr > 0:
                    ys.append(pr)
        y_lo = min(ys) * 0.78
        y_hi = max(ys) * 1.22

        def elems(sx, sy, pl, pt, pw, ph, series=series, wl=wl):
            out = []
            for l in focus_langs:
                col = LANG_COLORS[l]
                tr_pts = [(s, series[sl]["languages"][l]["steady_kernel_ms"]["median"]) for s, sl in ((1.0, "1x"), (2.0, "2x"), (4.0, "4x"), (8.0, "8x"))]
                # Full dashed curve joining training + frozen interp predictions.
                curve = []
                for s, sl in ((1.0, "1x"), (1.5, "1.5x"), (2.0, "2x"), (3.0, "3x"), (4.0, "4x"), (6.0, "6x"), (8.0, "8x")):
                    if sl in ("1.5x", "3x", "6x"):
                        v = frozen["predictions"][wl]["steady_kernel_ms"][l][sl]["selected_pred_ms"]
                    else:
                        v = series[sl]["languages"][l]["steady_kernel_ms"]["median"]
                    curve.append((sx(s), sy(v)))
                out.append(f"<polyline points='{' '.join(f'{x:.1f},{y:.1f}' for x, y in curve)}' fill='none' stroke='{col}' stroke-width='1.5' stroke-dasharray='4,2'/>")
                for s, v in tr_pts:
                    out.append(f"<circle cx='{sx(s):.1f}' cy='{sy(v):.1f}' r='3.1' fill='{col}'/>")
                for s, sl in ((1.5, "1.5x"), (3.0, "3x"), (6.0, "6x")):
                    pred_v = frozen["predictions"][wl]["steady_kernel_ms"][l][sl]["selected_pred_ms"]
                    act_v = series[sl]["languages"][l]["steady_kernel_ms"]["median"]
                    out.append(draw_diamond(sx(s), sy(pred_v), 3.6, col, False))
                    if act_v and act_v > 0:
                        out.append(f"<rect x='{sx(s)-3.0:.1f}' y='{sy(act_v)-3.0:.1f}' width='6' height='6' fill='{col}'/>")
            return out

        sel_pill = summary["workloads"][wl]["selected_models_steady"]["pill"]
        svg = make_svg_panel(586, 195, xt, (y_lo, y_hi), (0.9, 8.8), True, True, "kernel ms (log)", elems)
        cards.append(f"<div class='card'><div class='card-title'>{html.escape(WL_TITLES[wl])}</div><div class='card-sub'>Pill selected model: {html.escape(sel_pill)} | Showing Pill, GCC, Go</div>{svg}</div>")

    # Full-coverage parity scatter across all 6 languages x 8 workloads x 3 interp scales (144 pts).
    pts = [
        (r["predicted_ms"], r["actual_ms"], r["lang"], r["workload"])
        for r in summary["prediction_errors"]
        if r["metric"] == "steady_kernel_ms" and r["kind"] == "interp" and r["model_role"] == "selected" and r["status"] == "ok"
    ]
    scat = parity_scatter_svg(pts, 1190, 225, f"All {len(pts)} withheld interpolation points (6 langs x 8 workloads x 3 scales)", "diamond")
    body = f"<div class='grid-2'>{''.join(cards)}</div><div class='card' style='margin-top:14px'><div class='card-title'>Parity Plot: Frozen Interpolated Estimate vs Measured Actual (All 6 Languages)</div>{scat}</div>"
    doc = page_html(
        "04. Interpolation: Frozen Estimates vs Measured Actual (1.5x, 3x, 6x)",
        "Trained strictly on {1x, 2x, 4x, 8x} and frozen before running {1.5x, 3x, 6x}. Hollow diamonds = interpolated estimates; filled squares = withheld actuals.",
        lang_legend(focus_langs, [MARKER_MEASURED, MARKER_INTERP, MARKER_ACTUAL_HELD]),
        body,
        f"Linux x86-64 (WSL2) | Parity plot includes all 6 languages (Pill, GCC, Clang, G++, Rust, Go) | Freeze verified: {summary['integrity_audit']['frozen_before_interp']}",
    )
    render_png(exe, doc, PLOTS_DIR / "04_interpolation_pred_vs_act.png")


def plot_05_extrapolation(summary: dict, frozen: dict, exe: str):
    focus_langs = ["pill", "gcc", "rust"]
    xt = [(s, SCALE_LABELS[s]) for s in (1.0, 2.0, 4.0, 8.0, 16.0, 32.0)]
    cards = []
    for wl in WORKLOADS:
        series = {p["scale_label"]: p for p in summary["workloads"][wl]["series"]}
        ys = []
        for sl in ("1x", "2x", "4x", "8x", "16x", "32x"):
            for l in focus_langs:
                m = series[sl]["languages"][l]["steady_kernel_ms"]["median"]
                if m and m > 0:
                    ys.append(m)
        for sl in ("16x", "32x"):
            for l in focus_langs:
                pr = frozen["predictions"][wl]["steady_kernel_ms"][l][sl]["selected_pred_ms"]
                if pr and pr > 0:
                    ys.append(pr)
        y_lo = min(ys) * 0.78
        y_hi = max(ys) * 1.25

        def elems(sx, sy, pl, pt, pw, ph, series=series, wl=wl):
            out = []
            # Vertical divider separating training region (<=8x) and extrapolation region (>8x).
            xdiv = sx(11.3)
            out.append(f"<rect x='{xdiv:.1f}' y='{pt}' width='{pl+pw-xdiv:.1f}' height='{ph}' fill='#fff7ed' opacity='0.55'/>")
            out.append(f"<line x1='{xdiv:.1f}' y1='{pt}' x2='{xdiv:.1f}' y2='{pt+ph}' stroke='#ea580c' stroke-width='1' stroke-dasharray='4,3'/>")
            out.append(f"<text x='{xdiv+4:.1f}' y='{pt+10:.1f}' font-size='8.5' fill='#c2410c' font-weight='700'>Extrapolated</text>")
            for l in focus_langs:
                col = LANG_COLORS[l]
                tr_pts = [(s, series[sl]["languages"][l]["steady_kernel_ms"]["median"]) for s, sl in ((1.0, "1x"), (2.0, "2x"), (4.0, "4x"), (8.0, "8x"))]
                out.append(f"<polyline points='{' '.join(f'{sx(s):.1f},{sy(v):.1f}' for s, v in tr_pts)}' fill='none' stroke='{col}' stroke-width='1.8'/>")
                # Dotted prediction segment from 8x -> 16x -> 32x.
                p_pts = [
                    (8.0, series["8x"]["languages"][l]["steady_kernel_ms"]["median"]),
                    (16.0, frozen["predictions"][wl]["steady_kernel_ms"][l]["16x"]["selected_pred_ms"]),
                    (32.0, frozen["predictions"][wl]["steady_kernel_ms"][l]["32x"]["selected_pred_ms"]),
                ]
                out.append(f"<polyline points='{' '.join(f'{sx(s):.1f},{sy(v):.1f}' for s, v in p_pts)}' fill='none' stroke='{col}' stroke-width='1.6' stroke-dasharray='2,2'/>")
                for s, v in tr_pts:
                    out.append(f"<circle cx='{sx(s):.1f}' cy='{sy(v):.1f}' r='3.0' fill='{col}'/>")
                for s, sl in ((16.0, "16x"), (32.0, "32x")):
                    pred_v = frozen["predictions"][wl]["steady_kernel_ms"][l][sl]["selected_pred_ms"]
                    act_v = series[sl]["languages"][l]["steady_kernel_ms"]["median"]
                    out.append(draw_triangle(sx(s), sy(pred_v), 3.8, col, False))
                    if act_v and act_v > 0:
                        out.append(f"<rect x='{sx(s)-3.0:.1f}' y='{sy(act_v)-3.0:.1f}' width='6' height='6' fill='{col}'/>")
            return out

        sel_pill = summary["workloads"][wl]["selected_models_steady"]["pill"]
        theo = summary["workloads"][wl]["theoretical_model"]
        svg = make_svg_panel(586, 195, xt, (y_lo, y_hi), (0.9, 36.0), True, True, "kernel ms (log)", elems)
        cards.append(f"<div class='card'><div class='card-title'>{html.escape(WL_TITLES[wl])}</div><div class='card-sub'>Pill selected: {html.escape(sel_pill)} (theory: {html.escape(theo)}) | Showing Pill, GCC, Rust</div>{svg}</div>")

    pts = [
        (r["predicted_ms"], r["actual_ms"], r["lang"], r["workload"])
        for r in summary["prediction_errors"]
        if r["metric"] == "steady_kernel_ms" and r["kind"] == "extrap" and r["model_role"] == "selected" and r["status"] == "ok"
    ]
    scat = parity_scatter_svg(pts, 1190, 225, f"All {len(pts)} frozen extrapolation points (6 langs x 8 workloads x 2 scales)", "triangle")
    body = f"<div class='grid-2'>{''.join(cards)}</div><div class='card' style='margin-top:14px'><div class='card-title'>Parity Plot: Frozen Extrapolated Prediction vs Measured Actual (All 6 Languages)</div>{scat}</div>"
    doc = page_html(
        "05. Extrapolation: Frozen Predictions vs Measured Actual (16x, 32x)",
        "Trained strictly on {1x, 2x, 4x, 8x} and frozen before running {16x, 32x}. Hollow triangles = extrapolated predictions; filled squares = withheld actuals.",
        lang_legend(focus_langs, [MARKER_MEASURED, MARKER_EXTRAP, MARKER_ACTUAL_HELD]),
        body,
        f"Linux x86-64 (WSL2) | Parity plot includes all 6 languages | Freeze verified: {summary['integrity_audit']['frozen_before_extrap']}",
    )
    render_png(exe, doc, PLOTS_DIR / "05_extrapolation_pred_vs_act.png")


def err_color(e: float) -> tuple[str, str]:
    if e < 5.0:
        return "#dcfce7", "#14532d"
    if e < 15.0:
        return "#fef9c3", "#713f12"
    if e < 30.0:
        return "#ffedd5", "#7c2d12"
    return "#fee2e2", "#7f1d1d"


def plot_06_prediction_errors(summary: dict, exe: str):
    rows = [r for r in summary["prediction_errors"] if r["metric"] == "steady_kernel_ms" and r["status"] == "ok"]

    def make_heatmap(kind: str, title: str) -> str:
        head = "<tr><th>Workload</th>" + "".join(f"<th>{html.escape(LANG_NAMES[l])}</th>" for l in LANGS) + "<th>Mean</th></tr>"
        trs = []
        for wl in WORKLOADS:
            tds = [f"<td class='wl'>{html.escape(wl)}</td>"]
            wl_vals = []
            for l in LANGS:
                vals = [r["rel_error_pct"] for r in rows if r["kind"] == kind and r["model_role"] == "selected" and r["workload"] == wl and r["lang"] == l]
                if vals:
                    m = sum(vals) / len(vals)
                    wl_vals.append(m)
                    bg, fg = err_color(m)
                    tds.append(f"<td style='background:{bg};color:{fg};font-weight:700'>{m:.1f}%</td>")
                else:
                    tds.append("<td>-</td>")
            wm = sum(wl_vals) / len(wl_vals) if wl_vals else 0.0
            bg, fg = err_color(wm)
            tds.append(f"<td style='background:{bg};color:{fg};font-weight:800'>{wm:.1f}%</td>")
            trs.append("<tr>" + "".join(tds) + "</tr>")
        return f"<div class='card'><div class='card-title'>{html.escape(title)}</div><table class='hm'><thead>{head}</thead><tbody>{''.join(trs)}</tbody></table></div>"

    hm_interp = make_heatmap("interp", "Interpolation Mean E (%) — 1.5x, 3x, 6x (selected_model)")
    hm_extrap = make_heatmap("extrap", "Extrapolation Mean E (%) — 16x, 32x (selected_model)")

    # Bar chart comparing model families (median E% for interp vs extrap).
    roles = [
        ("selected", "Selected"),
        ("theoretical", "Theoretical"),
        ("cand_linear", "O(n)"),
        ("cand_nlogn", "O(n log n)"),
        ("cand_n1_5", "O(n^1.5)"),
        ("cand_quad", "O(n^2)"),
        ("cand_cubic", "O(n^3)"),
        ("cand_power_law", "Power law"),
    ]
    agg = summary["aggregate_prediction_errors"]["steady_kernel_ms"]
    # Cap chart height at 100% visually with exact numeric label above bar if exceeded.
    cap = 100.0
    bw, bh = 1190, 230
    pl, pr, pt, pb = 54, 20, 20, 42
    pw, ph = bw - pl - pr, bh - pt - pb
    svg = [f"<svg width='{bw}' height='{bh}' viewBox='0 0 {bw} {bh}' xmlns='http://www.w3.org/2000/svg'>"]
    svg.append(f"<rect x='{pl}' y='{pt}' width='{pw}' height='{ph}' fill='#fcfdff' stroke='#e2e8f0'/>")
    for gv in (0, 25, 50, 75, 100):
        yy = pt + ph - (gv / cap) * ph
        svg.append(f"<line x1='{pl}' y1='{yy:.1f}' x2='{pl+pw}' y2='{yy:.1f}' stroke='#e2e8f0' stroke-width='0.8'/>")
        svg.append(f"<text x='{pl-6}' y='{yy+3.2:.1f}' text-anchor='end' font-size='9.5' fill='#475569'>{gv}%</text>")
    grp_w = pw / len(roles)
    for i, (rk, rlabel) in enumerate(roles):
        cx = pl + grp_w * (i + 0.5)
        for j, (kind, col) in enumerate((("interp", "#0f766e"), ("extrap", "#ea580c"))):
            med = agg[kind][rk]["median_rel_err_pct"]
            hval = min(med, cap)
            bh_px = (hval / cap) * ph
            bx = cx - 30 + j * 32
            by = pt + ph - bh_px
            svg.append(f"<rect x='{bx:.1f}' y='{by:.1f}' width='28' height='{bh_px:.1f}' fill='{col}' rx='2'/>")
            txt = f"{med:.1f}%" if med < 100 else f"{med:.0f}%*"
            svg.append(f"<text x='{bx+14:.1f}' y='{max(pt+10, by-4):.1f}' text-anchor='middle' font-size='8.5' font-weight='700' fill='{col}'>{txt}</text>")
        svg.append(f"<text x='{cx:.1f}' y='{pt+ph+16:.1f}' text-anchor='middle' font-size='10.5' font-weight='600' fill='#334155'>{html.escape(rlabel)}</text>")
    svg.append(f"<text x='14' y='{pt+ph/2:.1f}' transform='rotate(-90 14 {pt+ph/2:.1f})' text-anchor='middle' font-size='10' fill='#64748b' font-weight='600'>Median E (%)</text>")
    svg.append("</svg>")

    leg = (
        "<div class='legend'>"
        "<span class='leg-item'><span style='width:12px;height:12px;background:#dcfce7;border:1px solid #86efac;display:inline-block'></span>&lt;5%</span>"
        "<span class='leg-item'><span style='width:12px;height:12px;background:#fef9c3;border:1px solid #fde047;display:inline-block'></span>5-15%</span>"
        "<span class='leg-item'><span style='width:12px;height:12px;background:#ffedd5;border:1px solid #fdba74;display:inline-block'></span>15-30%</span>"
        "<span class='leg-item'><span style='width:12px;height:12px;background:#fee2e2;border:1px solid #fca5a5;display:inline-block'></span>&gt;30%</span>"
        "<span class='leg-sep'></span>"
        "<span class='leg-item'><span style='width:12px;height:12px;background:#0f766e;display:inline-block'></span>Interpolation median E (%)</span>"
        "<span class='leg-item'><span style='width:12px;height:12px;background:#ea580c;display:inline-block'></span>Extrapolation median E (%)</span>"
        "</div>"
    )
    body = f"<div class='grid-2'>{hm_interp}{hm_extrap}</div><div class='card' style='margin-top:14px'><div class='card-title'>Median Relative Prediction Error E (%) by Model Family (Steady-State Kernel, All 8 Workloads x 6 Languages)</div><div class='card-sub'>* Bars capped at 100% for readability; exact median E (%) printed above each bar. E = |predicted - actual| / actual * 100.</div>{''.join(svg)}</div>"
    doc = page_html(
        "06. Prediction Error Summary: Interpolation vs Extrapolation",
        "Relative error E = |predicted - actual| / actual x 100 on steady-state kernel runtime. Predictions were frozen before measuring withheld sizes.",
        leg,
        body,
        f"Linux x86-64 (WSL2) | {summary['environment']['cpu_model']} | Total rows evaluated: {len(rows)}",
    )
    render_png(exe, doc, PLOTS_DIR / "06_prediction_errors.png")


def plot_07_memory_vs_size(summary: dict, exe: str):
    heap_wls = ["count_bytes", "arena_graph", "simd_dot", "qsort", "matmul", "nbody"]
    xt = [(s, SCALE_LABELS[s]) for s in SCALES_ALL]
    cards = []
    for wl in heap_wls:
        series = summary["workloads"][wl]["series"]
        ys = [
            p["languages"][l]["steady_rss_mib"]
            for p in series for l in LANGS
            if p["languages"][l]["steady_rss_mib"] is not None and p["languages"][l]["steady_rss_mib"] > 0
        ]
        theory_mib = [p["bytes_alloc"] / (1024.0 * 1024.0) for p in series if p["bytes_alloc"] > 0]
        all_y = ys + theory_mib
        y_lo = 0.0
        y_hi = max(all_y) * 1.15
        use_log_y = (max(all_y) / max(0.05, min(ys))) > 25.0
        if use_log_y:
            y_lo = max(0.1, min(ys) * 0.7)

        def elems(sx, sy, pl, pt, pw, ph, series=series):
            out = []
            # Theoretical raw payload buffer line.
            t_pts = [(sx(p["scale_nominal"]), sy(max(y_lo if use_log_y else 0.0, p["bytes_alloc"] / (1024.0 * 1024.0)))) for p in series if p["bytes_alloc"] > 0]
            if len(t_pts) >= 2:
                out.append(f"<polyline points='{' '.join(f'{x:.1f},{y:.1f}' for x, y in t_pts)}' fill='none' stroke='#94a3b8' stroke-width='1.3' stroke-dasharray='4,3'/>")
            for l in reversed(LANGS):
                col = LANG_COLORS[l]
                sw = LANG_WIDTHS[l]
                pts_xy = [
                    (sx(p["scale_nominal"]), sy(p["languages"][l]["steady_rss_mib"]))
                    for p in series if p["languages"][l]["steady_rss_mib"] is not None
                ]
                if len(pts_xy) >= 2:
                    out.append(f"<polyline points='{' '.join(f'{x:.1f},{y:.1f}' for x, y in pts_xy)}' fill='none' stroke='{col}' stroke-width='{sw}'/>")
                for x, y in pts_xy:
                    out.append(f"<circle cx='{x:.1f}' cy='{y:.1f}' r='2.6' fill='{col}'/>")
            return out

        ylabel = "Peak RSS MiB" + (" (log)" if use_log_y else "")
        svg = make_svg_panel(586, 200, xt, (y_lo, y_hi), (0.9, 35.5), use_log_y, True, ylabel, elems)
        cards.append(f"<div class='card'><div class='card-title'>{html.escape(WL_TITLES[wl])}</div><div class='card-sub'>Dashed gray = theoretical allocated payload buffer (MiB)</div>{svg}</div>")

    # Baseline RSS comparison panel (empty, mat_loop 32x, http_parse 32x).
    base_groups = [
        ("empty (0x)", {l: summary["empty"][l]["max_rss_kb"]["median"] / 1024.0 for l in LANGS}),
        ("mat_loop (32x)", {l: summary["workloads"]["mat_loop"]["series"][-1]["languages"][l]["steady_rss_mib"] for l in LANGS}),
        ("http_parse (32x)", {l: summary["workloads"]["http_parse"]["series"][-1]["languages"][l]["steady_rss_mib"] for l in LANGS}),
    ]
    bw, bh = 1190, 175
    pl, pr, pt, pb = 54, 20, 16, 30
    pw, ph = bw - pl - pr, bh - pt - pb
    max_b = max(v for _, mp in base_groups for v in mp.values()) * 1.25
    svg = [f"<svg width='{bw}' height='{bh}' viewBox='0 0 {bw} {bh}' xmlns='http://www.w3.org/2000/svg'>"]
    svg.append(f"<rect x='{pl}' y='{pt}' width='{pw}' height='{ph}' fill='#fcfdff' stroke='#e2e8f0'/>")
    for gv in nice_lin_ticks(0, max_b, 5):
        yy = pt + ph - (gv / max_b) * ph
        svg.append(f"<line x1='{pl}' y1='{yy:.1f}' x2='{pl+pw}' y2='{yy:.1f}' stroke='#e2e8f0' stroke-width='0.8'/>")
        svg.append(f"<text x='{pl-6}' y='{yy+3.2:.1f}' text-anchor='end' font-size='9.5' fill='#475569'>{gv:.1f}</text>")
    grp_w = pw / len(base_groups)
    for gi, (glbl, mp) in enumerate(base_groups):
        gx = pl + grp_w * (gi + 0.5)
        for li, l in enumerate(LANGS):
            v = mp[l]
            bh_px = (v / max_b) * ph
            bx = gx - 108 + li * 36
            by = pt + ph - bh_px
            svg.append(f"<rect x='{bx:.1f}' y='{by:.1f}' width='30' height='{bh_px:.1f}' fill='{LANG_COLORS[l]}' rx='2'/>")
            svg.append(f"<text x='{bx+15:.1f}' y='{by-4:.1f}' text-anchor='middle' font-size='8.5' font-weight='700' fill='{LANG_COLORS[l]}'>{v:.2f}</text>")
        svg.append(f"<text x='{gx:.1f}' y='{pt+ph+16:.1f}' text-anchor='middle' font-size='10.5' font-weight='700' fill='#334155'>{html.escape(glbl)}</text>")
    svg.append(f"<text x='14' y='{pt+ph/2:.1f}' transform='rotate(-90 14 {pt+ph/2:.1f})' text-anchor='middle' font-size='9.5' fill='#64748b' font-weight='600'>Peak RSS MiB</text>")
    svg.append("</svg>")

    body = f"<div class='grid-2'>{''.join(cards)}</div><div class='card' style='margin-top:14px'><div class='card-title'>Baseline Peak RSS for Zero/Tiny-Heap Workloads (MiB)</div>{''.join(svg)}</div>"
    doc = page_html(
        "07. Peak Memory Usage (ru_maxrss) vs Input Size",
        "Measured via isolated C wait4 launcher (zero Python parent RSS inheritance). Lower is better.",
        lang_legend(extra_markers=[MARKER_MEASURED]),
        body,
        f"Linux x86-64 (WSL2) | {summary['environment']['cpu_model']} | All points measured (steady-state median ru_maxrss)",
    )
    render_png(exe, doc, PLOTS_DIR / "07_memory_vs_size.png")


def main():
    PLOTS_DIR.mkdir(parents=True, exist_ok=True)
    summary = json.loads((RESULTS_DIR / "combined_summary.json").read_text(encoding="utf-8"))
    frozen = json.loads((RESULTS_DIR / "frozen_predictions.json").read_text(encoding="utf-8"))
    exe = find_browser()
    plot_01_runtime_vs_size(summary, exe)
    plot_02_normalized_runtime(summary, exe)
    plot_03_relative_speedup(summary, frozen, exe)
    plot_04_interpolation(summary, frozen, exe)
    plot_05_extrapolation(summary, frozen, exe)
    plot_06_prediction_errors(summary, exe)
    plot_07_memory_vs_size(summary, exe)


if __name__ == "__main__":
    main()
