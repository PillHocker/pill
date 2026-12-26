"""Build and time the Linux benchmarks. Started inside WSL by run.ps1."""
import argparse
import html
import json
import math
import os
import random
import re
import shutil
import statistics
import subprocess
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

SUITE = {
    "fib": "fib(38), naive recursion",
    "count_bytes": "4 MB buffer, 32 passes",
    "arena_graph": "10.2M graph hops",
    "mat_loop": "200 × 256 × 256",
    "simd_dot": "2,000 × 16,384 i32",
    "http_parse": "500,000 requests",
}
ALTERED = {
    "fib_xor": "fib with one extra ^ 1",
    "count_bytes_lt11": "count_bytes with < 11 instead of == '\\n'",
    "count_bytes_two": "count_bytes counting '\\n' and '\\r'",
}
LANGS = {
    "pill": "Pill",
    "blood": "Blood",
    "bloodwrap": "Blood (wrap)",
    "gcc": "GCC (C)",
    "clang": "Clang (C)",
    "cpp": "G++ (C++)",
    "rust": "Rust",
    "go": "Go",
}
BENCHES = ["empty", *SUITE, *ALTERED]
C_FLAGS = ["-O3", "-march=native", "-ffp-contract=off"]
CPP_FLAGS = ["-O3", "-march=native", "-ffp-contract=off", "-Drestrict=__restrict__", "-fpermissive", "-w", "-x", "c++"]
RUST_FLAGS = ["-C", "opt-level=3", "-C", "target-cpu=native"]


def run(cmd, cwd=None):
    p = subprocess.run(cmd, cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    if p.returncode != 0:
        raise SystemExit(f"failed: {' '.join(map(str, cmd))}\n{p.stdout}")
    return p.stdout.strip()


def find_blood():
    path = shutil.which("blood") or str(Path.home() / ".blood/bin/blood")
    if not os.access(path, os.X_OK):
        raise SystemExit("blood not found on PATH or in ~/.blood/bin")
    return path


def find_rustc():
    path = shutil.which("rustc") or str(Path.home() / ".cargo/bin/rustc")
    if os.access(path, os.X_OK):
        return path
    return None


def build_blood(blood, code, out_exe, pkg_dir):
    (pkg_dir / "src").mkdir(parents=True)
    (pkg_dir / "package.blood").write_text('Package { name: "app", entry: "app.main" }\n')
    (pkg_dir / "src/app.blood").write_text(code)
    run([blood, "build", "--release", "--opt", "3", "-o", out_exe], cwd=pkg_dir)
    shutil.rmtree(pkg_dir)  # each package leaves a ~75 MB store, and /tmp is often RAM


def build_one(b, src, pill_dir, out, blood, rustc):
    shutil.copy(pill_dir / f"{b}.pill.elf", out / f"{b}.pill")
    (out / f"{b}.pill").chmod(0o755)
    for cc in ("gcc", "clang"):
        run([cc, *C_FLAGS, src / f"{b}.c", "-o", out / f"{b}.{cc}"])
    if shutil.which("g++"):
        run(["g++", *CPP_FLAGS, src / f"{b}.c", "-o", out / f"{b}.cpp"])
    if (src / f"{b}.go").exists():
        run(["go", "build", "-o", out / f"{b}.go", src / f"{b}.go"])
    if rustc and (src / f"{b}.rs").exists():
        run([rustc, *RUST_FLAGS, src / f"{b}.rs", "-o", out / f"{b}.rust"])
    if blood and (src / f"{b}.blood").exists():
        code = (src / f"{b}.blood").read_text()
        # Blood traps on integer overflow by default; "bloodwrap" turns that off everywhere.
        wrapped = code.replace(" @overflow(wrap)", "")
        wrapped = re.sub(r"^@overflow\(wrap\)\s*\n", "", wrapped, flags=re.M)
        wrapped = re.sub(r"^pub fn", "@overflow(wrap)\npub fn", wrapped, flags=re.M)
        for lang, text in (("blood", code), ("bloodwrap", wrapped)):
            build_blood(blood, text, out / f"{b}.{lang}", out / f"pkg_{b}_{lang}")


def build_set(names, src, pill_dir, out, blood, rustc):
    with ThreadPoolExecutor(max_workers=3) as pool:
        list(pool.map(lambda b: build_one(b, src, pill_dir, out, blood, rustc), names))


def available_langs_for(names, out):
    jobs = []
    for b in names:
        for l in LANGS:
            if (out / f"{b}.{l}").exists():
                jobs.append((b, l))
    return jobs


def median_ci95(samples):
    """Return (median, lo95, hi95) using distribution-free order-statistic 95% CI."""
    xs = sorted(samples)
    n = len(xs)
    med = statistics.median(xs)
    if n < 3:
        return med, xs[0], xs[-1]
    half = 1.96 * math.sqrt(n) / 2.0
    lo_i = max(0, int(math.floor(n / 2.0 - half)))
    hi_i = min(n - 1, int(math.ceil(n / 2.0 + half)) - 1)
    if hi_i < lo_i:
        hi_i = lo_i
    return med, xs[lo_i], xs[hi_i]


def geomean_ratio(ms, names, other_lang):
    """Geometric mean of (Pill / other_lang) over names where both exist."""
    ratios = []
    for b in names:
        if (b, "pill") in ms and (b, other_lang) in ms and ms[b, other_lang] > 0:
            ratios.append(ms[b, "pill"] / ms[b, other_lang])
    if not ratios:
        return None
    return math.exp(sum(math.log(r) for r in ratios) / len(ratios))


def measure(out, runs, jobs, wrong=None):
    """Return (medians, ci95) per job. Different exit codes are fatal, unless `wrong` collects Pill's mismatches."""
    times = {j: [] for j in jobs}
    exits = {}
    pill_exits = {}
    for i in range(runs + 1):  # the first round is warmup
        random.shuffle(jobs)
        for b, l in jobs:
            exe = str(out / f"{b}.{l}")
            t = time.perf_counter()
            pid = os.posix_spawn(exe, [exe], os.environ)
            _, status = os.waitpid(pid, 0)
            t = (time.perf_counter() - t) * 1e3
            code = os.waitstatus_to_exitcode(status)
            if wrong is not None and l == "pill":
                pill_exits[b] = code
            elif exits.setdefault(b, code) != code:
                raise SystemExit(f"{b}: {l} exited {code}, expected {exits[b]}")
            if i:
                times[b, l].append(t)
    if wrong is not None:
        wrong += sorted(b for b, code in pill_exits.items() if code != exits[b])
    meds, cis = {}, {}
    for j, v in times.items():
        m, lo, hi = median_ci95(v)
        meds[j] = m
        cis[j] = (lo, hi)
    return meds, cis


def nested(ms):
    out = {}
    for (b, l), v in ms.items():
        out.setdefault(b, {})[l] = round(v, 3)
    return out


def nested_ci(cis):
    out = {}
    for (b, l), (lo, hi) in cis.items():
        out.setdefault(b, {})[l] = [round(lo, 3), round(hi, 3)]
    return out


def table(names, ms, active_langs):
    head = "".join(f"<th>{html.escape(active_langs[l])}</th>" for l in active_langs)
    rows = []
    for b, desc in names.items():
        best = min(ms[b, l] for l in active_langs)
        cells = "".join(
            f'<td class="mono{" best" if ms[b, l] == best else ""}">{ms[b, l]:.2f}</td>' for l in active_langs
        )
        rows.append(f"<tr><td>{html.escape(desc)}</td>{cells}</tr>")
    return (
        '<div class="table-wrap"><table><thead><tr><th>Median ms</th>'
        f"{head}</tr></thead><tbody>\n" + "\n".join(rows) + "\n</tbody></table></div>"
    )


def render(ms, sizes, versions, runs, active_langs):
    fastest = sum(min(active_langs, key=lambda l: ms[b, l]) == "pill" for b in SUITE)
    beats = sum(ms[b, "pill"] < ms[b, "blood"] for b in SUITE)
    parts = [
        f'<p class="summary">Pill has the lowest median on {fastest} of {len(SUITE)} benchmarks, '
        f"and a lower median than Blood's default build on {beats} of {len(SUITE)}.</p>",
        f'<p class="meta">WSL · {html.escape(versions)} · median of {runs} interleaved runs, '
        "process startup included · all exit codes match · shorter bars are faster</p>",
        '<div class="grid">',
    ]
    for b, desc in SUITE.items():
        worst = max(ms[b, l] for l in active_langs)
        parts.append(
            f'<div class="panel"><div class="panel-head"><span class="panel-title">{b}</span>'
            f'<span class="panel-sub">{html.escape(desc)}</span></div>'
        )
        for i, l in enumerate(sorted(active_langs, key=lambda l: ms[b, l])):
            v = ms[b, l]
            parts.append(
                f'<div class="bar-row"><span class="bar-label{" pill" if l == "pill" else ""}">'
                f'{html.escape(active_langs[l])}</span><div class="bar-track"><div class="bar-fill fill-{l}" '
                f'style="width:{v / worst * 100:.1f}%"></div></div>'
                f'<span class="bar-val{" best" if i == 0 else ""}">{v:.2f} ms</span></div>'
            )
        parts.append("</div>")
    parts += [
        "</div>",
        "<h2>Same benchmarks, slightly altered</h2>",
        '<p class="meta">pillc has dedicated optimizations for the loop in count_bytes (counting bytes that '
        "pass one comparison with a constant) and for the exact recursion in fib. The first also covers the "
        "&lt; 11 variant; the other two variants fall outside both.</p>",
        table(ALTERED, ms, active_langs),
        "<h2>Startup and binary size</h2>",
        table({"empty": "Empty program"}, ms, active_langs),
        '<p class="meta">fib binary: '
        + " · ".join(f"{html.escape(active_langs[l])} {sizes[l]:,} B" for l in active_langs)
        + "</p>",
    ]
    return "\n".join(parts)


def print_table(title, names, ms, cis, langs):
    print(f"\n=== {title} (median ms [95% CI]) ===")
    print(f"{'program':18}" + "".join(f"{LANGS[l]:>22}" for l in langs))
    for b in names:
        cells = []
        for l in langs:
            if (b, l) in ms:
                lo, hi = cis[b, l]
                cells.append(f"{ms[b, l]:7.2f} [{lo:5.2f},{hi:5.2f}]")
            else:
                cells.append(f"{'—':>22}")
        print(f"{b:18}" + "".join(f"{c:>22}" for c in cells))


def print_geomeans(label, names, ms, langs):
    others = [l for l in langs if l != "pill"]
    parts = []
    for l in others:
        gm = geomean_ratio(ms, names, l)
        if gm is not None:
            parts.append(f"{LANGS[l]}={gm:.3f}x")
    if parts:
        print(f"geomean Pill/other ({label}, {len(names)} progs): " + "  ".join(parts))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--pill-dir", type=Path, required=True)
    ap.add_argument("--runs", type=int, default=20)
    ap.add_argument("--html", type=Path)
    ap.add_argument("--json", type=Path)
    ap.add_argument("--probe-src", type=Path)
    ap.add_argument("--hidden-src", type=Path)
    ap.add_argument("--no-blood", action="store_true")
    ap.add_argument("--no-rust", action="store_true")
    args = ap.parse_args()
    if args.no_blood and args.html:
        raise SystemExit("--html needs Blood")
    blood = None if args.no_blood else find_blood()
    rustc = None if args.no_rust else find_rustc()
    if not blood:
        del LANGS["blood"], LANGS["bloodwrap"]
    if not rustc:
        del LANGS["rust"]
        if not args.no_rust:
            print("note: rustc not found in WSL PATH or ~/.cargo/bin; skipping Rust")
    if not shutil.which("g++"):
        del LANGS["cpp"]

    active_langs = list(LANGS.keys())
    with tempfile.TemporaryDirectory(prefix="pill_bench_") as d:
        out = Path(d)
        build_set(BENCHES, Path(__file__).resolve().parent, args.pill_dir, out, blood, rustc)
        ms, cis = measure(out, args.runs, available_langs_for(BENCHES, out))
        probes, probe_cis, probe_names, wrong = {}, {}, [], []
        if args.probe_src:
            pout = out / "probes"
            pout.mkdir()
            probe_names = sorted(p.stem for p in args.probe_src.glob("*.c"))
            build_set(probe_names, args.probe_src, args.pill_dir / "probes", pout, blood, rustc)
            probes, probe_cis = measure(pout, args.runs, available_langs_for(probe_names, pout), wrong)
        hidden_geomeans = {}
        hidden_count = 0
        hidden_wrong = []
        if args.hidden_src and args.hidden_src.exists():
            hout = out / "hidden"
            hout.mkdir()
            hnames = sorted(p.stem for p in args.hidden_src.glob("*.c"))
            hidden_count = len(hnames)
            if hnames:
                build_set(hnames, args.hidden_src, args.pill_dir / "hidden", hout, blood, rustc)
                hms, _ = measure(hout, args.runs, available_langs_for(hnames, hout), hidden_wrong)
                for l in active_langs:
                    if l != "pill":
                        gm = geomean_ratio(hms, hnames, l)
                        if gm is not None:
                            hidden_geomeans[l] = round(gm, 4)
        sizes = {l: (out / f"fib.{l}").stat().st_size for l in active_langs}

    cpu = re.search(r"model name\s*: (.*)", Path("/proc/cpuinfo").read_text())
    versions = " · ".join([
        cpu.group(1) if cpu else "unknown CPU",
        *([" ".join(run([blood, "--version"]).split()[:2])] if blood else []),
        "gcc " + run(["gcc", "-dumpfullversion"]),
        "g++ " + run(["g++", "-dumpfullversion"]),
        "clang " + run(["clang", "-dumpversion"]),
        run(["go", "version"]).split()[2],
        *([" ".join(run([rustc, "--version"]).split()[:2])] if rustc else []),
    ])
    print(versions)
    print_table("Main suite", BENCHES, ms, cis, active_langs)
    main9 = [*SUITE, *ALTERED]
    print_geomeans("main 9", main9, ms, active_langs)

    if probe_names:
        print_table("Probes", probe_names, probes, probe_cis, active_langs)
        if wrong:
            print("WRONG ANSWERS from Pill in probes:", wrong)
        print_geomeans("probes 8", probe_names, probes, active_langs)
        combined = {**ms, **probes}
        print_geomeans("all 17", main9 + probe_names, combined, active_langs)

    if hidden_count:
        if hidden_wrong:
            print("WRONG ANSWERS from Pill in hidden:", hidden_wrong)
        else:
            print(f"\nHidden suite ({hidden_count} programs): all answers match across all compilers")
        parts = [f"{LANGS[l]}={v:.3f}x" for l, v in hidden_geomeans.items()]
        print(f"geomean Pill/other (hidden {hidden_count} total): " + "  ".join(parts))

    if args.json:
        data = {
            "versions": versions,
            "runs": args.runs,
            "ms": nested(ms),
            "ci95": nested_ci(cis),
            "probes": nested(probes),
            "probes_ci95": nested_ci(probe_cis),
            "wrong": wrong,
            "hidden_count": hidden_count,
            "hidden_geomean": hidden_geomeans,
            "hidden_wrong": hidden_wrong,
        }
        args.json.write_text(json.dumps(data, indent=1) + "\n", encoding="utf-8", newline="\n")
        print("wrote", args.json)
    if args.html:
        html_langs = {k: v for k, v in LANGS.items() if k != "rust"}
        page = args.html.read_text(encoding="utf-8")
        block = "<!-- results:start -->\n" + render(ms, sizes, versions, args.runs, html_langs) + "\n<!-- results:end -->"
        page, n = re.subn(r"<!-- results:start -->.*<!-- results:end -->", lambda _: block, page, flags=re.S)
        if n != 1:
            raise SystemExit("results markers not found in " + str(args.html))
        args.html.write_text(page, encoding="utf-8", newline="\n")
        print("updated", args.html)


if __name__ == "__main__":
    main()
