"""Build and time the Linux benchmarks. Started inside WSL by run.ps1."""
import argparse
import html
import json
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
    "gcc": "GCC",
    "clang": "Clang",
    "go": "Go",
}
BENCHES = ["empty", *SUITE, *ALTERED]
C_FLAGS = ["-O3", "-march=native", "-ffp-contract=off"]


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


def build_one(b, src, pill_dir, out, blood):
    shutil.copy(pill_dir / f"{b}.pill.elf", out / f"{b}.pill")
    (out / f"{b}.pill").chmod(0o755)
    for cc in ("gcc", "clang"):
        run([cc, *C_FLAGS, src / f"{b}.c", "-o", out / f"{b}.{cc}"])
    run(["go", "build", "-o", out / f"{b}.go", src / f"{b}.go"])
    if not blood:
        return
    code = (src / f"{b}.blood").read_text()
    # Blood traps on integer overflow by default; "bloodwrap" turns that off everywhere.
    wrapped = code.replace(" @overflow(wrap)", "")
    wrapped = re.sub(r"^pub fn", "@overflow(wrap)\npub fn", wrapped, flags=re.M)
    for lang, text in (("blood", code), ("bloodwrap", wrapped)):
        pkg = out / f"pkg_{b}_{lang}"
        (pkg / "src").mkdir(parents=True)
        (pkg / "package.blood").write_text('Package { name: "app", entry: "app.main" }\n')
        (pkg / "src/app.blood").write_text(text)
        run([blood, "build", "--release", "--opt", "3", "-o", out / f"{b}.{lang}"], cwd=pkg)
        shutil.rmtree(pkg)  # each package leaves a ~75 MB store, and /tmp is often RAM


def build(src, pill_dir, out, blood):
    with ThreadPoolExecutor(max_workers=3) as pool:
        list(pool.map(lambda b: build_one(b, src, pill_dir, out, blood), BENCHES))


def build_probes(src, pill_dir, out):
    names = sorted(p.stem for p in src.glob("*.c"))
    for b in names:
        shutil.copy(pill_dir / f"{b}.pill.elf", out / f"{b}.pill")
        (out / f"{b}.pill").chmod(0o755)
        for cc in ("gcc", "clang"):
            run([cc, *C_FLAGS, src / f"{b}.c", "-o", out / f"{b}.{cc}"])
    return names


def measure(out, runs, jobs, wrong=None):
    """Median ms per job. Different exit codes are fatal, unless `wrong` collects Pill's mismatches."""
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
    return {j: statistics.median(v) for j, v in times.items()}


def nested(ms):
    out = {}
    for (b, l), v in ms.items():
        out.setdefault(b, {})[l] = round(v, 3)
    return out


def table(names, ms):
    head = "".join(f"<th>{html.escape(n)}</th>" for n in LANGS.values())
    rows = []
    for b, desc in names.items():
        best = min(ms[b, l] for l in LANGS)
        cells = "".join(
            f'<td class="mono{" best" if ms[b, l] == best else ""}">{ms[b, l]:.2f}</td>' for l in LANGS
        )
        rows.append(f"<tr><td>{html.escape(desc)}</td>{cells}</tr>")
    return (
        '<div class="table-wrap"><table><thead><tr><th>Median ms</th>'
        f"{head}</tr></thead><tbody>\n" + "\n".join(rows) + "\n</tbody></table></div>"
    )


def render(ms, sizes, versions, runs):
    fastest = sum(min(LANGS, key=lambda l: ms[b, l]) == "pill" for b in SUITE)
    beats = sum(ms[b, "pill"] < ms[b, "blood"] for b in SUITE)
    parts = [
        f'<p class="summary">Pill has the lowest median on {fastest} of {len(SUITE)} benchmarks, '
        f"and a lower median than Blood's default build on {beats} of {len(SUITE)}.</p>",
        f'<p class="meta">WSL · {html.escape(versions)} · median of {runs} interleaved runs, '
        "process startup included · all exit codes match · shorter bars are faster</p>",
        '<div class="grid">',
    ]
    for b, desc in SUITE.items():
        worst = max(ms[b, l] for l in LANGS)
        parts.append(
            f'<div class="panel"><div class="panel-head"><span class="panel-title">{b}</span>'
            f'<span class="panel-sub">{html.escape(desc)}</span></div>'
        )
        for i, l in enumerate(sorted(LANGS, key=lambda l: ms[b, l])):
            v = ms[b, l]
            parts.append(
                f'<div class="bar-row"><span class="bar-label{" pill" if l == "pill" else ""}">'
                f'{html.escape(LANGS[l])}</span><div class="bar-track"><div class="bar-fill fill-{l}" '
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
        table(ALTERED, ms),
        "<h2>Startup and binary size</h2>",
        table({"empty": "Empty program"}, ms),
        '<p class="meta">fib binary: '
        + " · ".join(f"{html.escape(LANGS[l])} {sizes[l]:,} B" for l in LANGS)
        + "</p>",
    ]
    return "\n".join(parts)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--pill-dir", type=Path, required=True)
    ap.add_argument("--runs", type=int, default=20)
    ap.add_argument("--html", type=Path)
    ap.add_argument("--json", type=Path)
    ap.add_argument("--probe-src", type=Path)
    ap.add_argument("--no-blood", action="store_true")
    args = ap.parse_args()
    if args.no_blood and args.html:
        raise SystemExit("--html needs Blood")
    blood = None if args.no_blood else find_blood()
    if not blood:
        del LANGS["blood"], LANGS["bloodwrap"]
    with tempfile.TemporaryDirectory(prefix="pill_bench_") as d:
        out = Path(d)
        build(Path(__file__).resolve().parent, args.pill_dir, out, blood)
        ms = measure(out, args.runs, [(b, l) for b in BENCHES for l in LANGS])
        probes, wrong = {}, []
        if args.probe_src:
            pout = out / "probes"
            pout.mkdir()
            names = build_probes(args.probe_src, args.pill_dir / "probes", pout)
            probes = measure(pout, args.runs, [(b, l) for b in names for l in ("pill", "gcc", "clang")], wrong)
        sizes = {l: (out / f"fib.{l}").stat().st_size for l in LANGS}
    cpu = re.search(r"model name\s*: (.*)", Path("/proc/cpuinfo").read_text())
    versions = " · ".join([
        cpu.group(1) if cpu else "unknown CPU",
        *([" ".join(run([blood, "--version"]).split()[:2])] if blood else []),
        "gcc " + run(["gcc", "-dumpfullversion"]),
        "clang " + run(["clang", "-dumpversion"]),
        run(["go", "version"]).split()[2],
    ])
    print(versions)
    print(f"{'median ms':18}" + "".join(f"{n:>14}" for n in LANGS.values()))
    for b in BENCHES:
        print(f"{b:18}" + "".join(f"{ms[b, l]:14.2f}" for l in LANGS))
    for b, row in nested(probes).items():
        note = "  WRONG ANSWER from Pill" if b in wrong else ""
        print(f"{b:18}" + "".join(f"{l}{v:10.2f}  " for l, v in row.items()) + note)
    if args.json:
        data = {"versions": versions, "runs": args.runs, "ms": nested(ms), "probes": nested(probes), "wrong": wrong}
        args.json.write_text(json.dumps(data, indent=1) + "\n", encoding="utf-8", newline="\n")
        print("wrote", args.json)
    if args.html:
        page = args.html.read_text(encoding="utf-8")
        block = "<!-- results:start -->\n" + render(ms, sizes, versions, args.runs) + "\n<!-- results:end -->"
        page, n = re.subn(r"<!-- results:start -->.*<!-- results:end -->", lambda _: block, page, flags=re.S)
        if n != 1:
            raise SystemExit("results markers not found in " + str(args.html))
        args.html.write_text(page, encoding="utf-8", newline="\n")
        print("updated", args.html)


if __name__ == "__main__":
    main()
