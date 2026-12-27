#!/usr/bin/env python3
"""WSL2 Linux build, validation, and scaling benchmark harness for Experiment A.

Uses Python 3 standard library only. Compiles stage-3 pillc and all benchmark
binaries in temporary directories that are deleted on exit.
"""
import argparse
import csv
import datetime as dt
import hashlib
import json
import math
import os
import platform
import random
import re
import shutil
import signal
import statistics
import subprocess
import sys
import tempfile
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

EXP_DIR = Path(__file__).resolve().parent.parent
REPO_ROOT = EXP_DIR.parent.parent
WORKLOAD_DIR = EXP_DIR / "workloads"
RESULTS_DIR = EXP_DIR / "results"

LANGS = ["pill", "gcc", "clang", "cpp", "rust", "go"]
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

PHASE_SCALES = {
    "validate": [(1, 1), (3, 2)],
    "train": [(1, 1), (2, 1), (4, 1), (8, 1)],
    "interp": [(3, 2), (3, 1), (6, 1)],
    "extrap": [(16, 1), (32, 1)],
}

ORDER_SEED = 20261227
INPUT_SEED = 0
COLD_TIMEOUT_S = 120.0
STEADY_TIMEOUT_S = 300.0
PILOT_TIMEOUT_S = 120.0

C_FLAGS = ["-O3", "-march=native", "-ffp-contract=off"]
CPP_FLAGS = ["-O3", "-march=native", "-ffp-contract=off", "-std=c++17", "-Drestrict=__restrict__", "-x", "c++"]
RUST_FLAGS = ["-C", "opt-level=3", "-C", "target-cpu=native"]
GO_FLAGS = []


def isqrt_u64(x: int) -> int:
    r = math.isqrt(x)
    return r


def workload_meta(name: str, num: int, den: int) -> dict:
    scale_nom = num / den
    if name == "count_bytes":
        n = (4194304 * num) // den
        return {"n_eff": n, "scale_eff": n / 4194304.0, "passes": 32, "work_units": n * 32, "bytes_alloc": n, "unit_label": "bytes_scanned"}
    if name == "arena_graph":
        n = (16384 * num) // den
        starts = (2000 * num) // den
        return {"n_eff": n, "scale_eff": n / 16384.0, "starts": starts, "work_units": 20 * starts * 256, "bytes_alloc": n * 32, "unit_label": "hops"}
    if name == "mat_loop":
        er = (200 * num) // den
        return {"n_eff": er, "scale_eff": er / 200.0, "work_units": er * 256 * 256, "bytes_alloc": 0, "unit_label": "loop_iters"}
    if name == "simd_dot":
        n = (16384 * num) // den
        return {"n_eff": n, "scale_eff": n / 16384.0, "rounds": 2000, "work_units": n * 2000, "bytes_alloc": n * 8, "unit_label": "mul_adds"}
    if name == "http_parse":
        iters = (500000 * num) // den
        return {"n_eff": iters, "scale_eff": iters / 500000.0, "work_units": iters, "bytes_alloc": 171, "unit_label": "requests"}
    if name == "qsort":
        n = (1000000 * num) // den
        return {"n_eff": n, "scale_eff": n / 1000000.0, "work_units": n * math.log2(n), "bytes_alloc": n * 8, "unit_label": "n_log2_n"}
    if name == "nbody":
        n = (32 * num) // den
        return {"n_eff": n, "scale_eff": n / 32.0, "steps": 2500, "work_units": 2500 * n * n, "bytes_alloc": n * 32, "unit_label": "pair_steps"}
    if name == "matmul":
        target = (16384 * num) // den
        r = isqrt_u64(target)
        n = max(4, ((r + 2) // 4) * 4)
        return {"n_eff": n, "scale_eff": (n * n) / (128.0 * 128.0), "rounds": 4, "work_units": 4 * n * n * n, "bytes_alloc": 3 * n * n * 8, "unit_label": "f64_mads"}
    raise ValueError(f"unknown workload {name}")


def scale_label(num: int, den: int) -> str:
    val = num / den
    if abs(val - round(val)) < 1e-9:
        return f"{int(round(val))}x"
    return f"{val:g}x"


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        while True:
            chunk = f.read(1 << 20)
            if not chunk:
                break
            h.update(chunk)
    return h.hexdigest()


def run_checked(cmd, cwd=None) -> str:
    p = subprocess.run(cmd, cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    if p.returncode != 0:
        raise SystemExit(f"command failed ({p.returncode}): {' '.join(map(str, cmd))}\n{p.stdout}")
    return p.stdout.strip()


def find_rustc() -> str:
    path = shutil.which("rustc") or str(Path.home() / ".cargo/bin/rustc")
    if not os.access(path, os.X_OK):
        raise SystemExit("rustc not found in PATH or ~/.cargo/bin")
    return path


def collect_environment(pillc: Path, rustc: str) -> dict:
    cpuinfo = Path("/proc/cpuinfo").read_text(encoding="utf-8", errors="replace")
    m_model = re.search(r"model name\s*:\s*(.*)", cpuinfo)
    cpu_model = m_model.group(1).strip() if m_model else "unknown"
    lscpu_out = run_checked(["lscpu"])
    cache_info = {}
    for key in ("CPU(s)", "Core(s) per socket", "Thread(s) per core", "L1d cache", "L1i cache", "L2 cache", "L3 cache"):
        m = re.search(rf"^{re.escape(key)}:\s*(.+)$", lscpu_out, flags=re.M)
        if m:
            cache_info[key] = m.group(1).strip()
    meminfo = {}
    for line in Path("/proc/meminfo").read_text(encoding="utf-8", errors="replace").splitlines():
        parts = line.split()
        if parts[0] in ("MemTotal:", "MemAvailable:", "SwapTotal:", "SwapFree:"):
            meminfo[parts[0].rstrip(":")] = f"{int(parts[1]) / 1024:.1f} MiB"

    return {
        "timestamp_utc": dt.datetime.now(dt.timezone.utc).isoformat(),
        "os": "Linux (WSL2)",
        "kernel": platform.release(),
        "arch": platform.machine(),
        "cpu_model": cpu_model,
        "cpu_topology": cache_info,
        "memory": meminfo,
        "order_seed": ORDER_SEED,
        "input_seed": INPUT_SEED,
        "compilers": {
            "pill": {
                "version": run_checked([str(pillc), "version"]),
                "flags": ["build", "--target", "linux"],
                "sha256": sha256_file(pillc),
            },
            "gcc": {
                "version": run_checked(["gcc", "--version"]).splitlines()[0],
                "flags": C_FLAGS,
            },
            "clang": {
                "version": run_checked(["clang", "--version"]).splitlines()[0],
                "flags": C_FLAGS,
            },
            "cpp": {
                "version": run_checked(["g++", "--version"]).splitlines()[0],
                "flags": CPP_FLAGS,
            },
            "rust": {
                "version": run_checked([rustc, "--version"]),
                "flags": RUST_FLAGS,
            },
            "go": {
                "version": run_checked(["go", "version"]),
                "flags": ["build"] + GO_FLAGS,
            },
        },
        "python_version": platform.python_version(),
        "timeouts_s": {"pilot": PILOT_TIMEOUT_S, "cold": COLD_TIMEOUT_S, "steady": STEADY_TIMEOUT_S},
    }


def build_all(pillc: Path, rustc: str, bin_dir: Path, workloads: list[str]) -> dict:
    all_names = ["empty"] + workloads
    sizes = {}

    def build_one(name: str):
        local_sizes = {}
        pill_src = WORKLOAD_DIR / f"{name}.pill"
        c_src = WORKLOAD_DIR / f"{name}.c"
        rs_src = WORKLOAD_DIR / f"{name}.rs"
        go_src = WORKLOAD_DIR / f"{name}.go"

        targets = [
            ("pill", [str(pillc), "build", "--target", "linux", str(pill_src), "-o", str(bin_dir / f"{name}.pill")]),
            ("gcc", ["gcc", *C_FLAGS, str(c_src), "-o", str(bin_dir / f"{name}.gcc")]),
            ("clang", ["clang", *C_FLAGS, str(c_src), "-o", str(bin_dir / f"{name}.clang")]),
            ("cpp", ["g++", *CPP_FLAGS, str(c_src), "-o", str(bin_dir / f"{name}.cpp")]),
            ("rust", [rustc, *RUST_FLAGS, str(rs_src), "-o", str(bin_dir / f"{name}.rust")]),
            ("go", ["go", "build", *GO_FLAGS, "-o", str(bin_dir / f"{name}.go"), str(go_src)]),
        ]
        for lang, cmd in targets:
            out_exe = bin_dir / f"{name}.{lang}"
            run_checked(cmd)
            out_exe.chmod(0o755)
            local_sizes[lang] = out_exe.stat().st_size
        return name, local_sizes

    with ThreadPoolExecutor(max_workers=4) as pool:
        for name, local_sizes in pool.map(build_one, all_names):
            sizes[name] = local_sizes
    return sizes


C_RUNNER_SRC = r"""
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/resource.h>
#include <sys/time.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

static volatile sig_atomic_t g_timed_out = 0;
static void on_alarm(int sig) { (void)sig; g_timed_out = 1; }

static int64_t now_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000000000LL + (int64_t)ts.tv_nsec;
}

int main(int argc, char **argv) {
    if (argc < 4) return 2;
    long timeout_ms = strtol(argv[1], NULL, 10);
    const char *out_path = argv[2];
    const char *exe = argv[3];

    int devnull = open("/dev/null", O_RDONLY);
    int out_fd = open(out_path, O_WRONLY | O_CREAT | O_TRUNC, 0600);
    if (devnull < 0 || out_fd < 0) return 3;

    struct sigaction sa;
    sa.sa_handler = on_alarm;
    sigemptyset(&sa.sa_mask);
    sa.sa_flags = 0;
    sigaction(SIGALRM, &sa, NULL);

    int64_t t0 = now_ns();
    pid_t pid = fork();
    if (pid < 0) return 4;
    if (pid == 0) {
        dup2(devnull, 0);
        dup2(out_fd, 1);
        dup2(out_fd, 2);
        close(devnull);
        close(out_fd);
        execv(exe, &argv[3]);
        _exit(127);
    }
    close(devnull);
    close(out_fd);

    if (timeout_ms > 0) {
        struct itimerval it;
        it.it_interval.tv_sec = 0;
        it.it_interval.tv_usec = 0;
        it.it_value.tv_sec = timeout_ms / 1000;
        it.it_value.tv_usec = (timeout_ms % 1000) * 1000;
        setitimer(ITIMER_REAL, &it, NULL);
    }

    int status = 0;
    struct rusage ru;
    for (;;) {
        pid_t w = wait4(pid, &status, 0, &ru);
        if (w == pid) break;
        if (w < 0 && errno == EINTR) {
            if (g_timed_out) {
                kill(pid, SIGKILL);
                wait4(pid, &status, 0, &ru);
                break;
            }
            continue;
        }
        return 5;
    }
    int64_t t1 = now_ns();

    struct itimerval zero = {{0, 0}, {0, 0}};
    setitimer(ITIMER_REAL, &zero, NULL);

    long rss_kb = ru.ru_maxrss;
    int64_t wall_ns = t1 - t0;
    if (g_timed_out) {
        printf("timeout -1 %lld %ld\n", (long long)wall_ns, rss_kb);
    } else if (WIFSIGNALED(status)) {
        int sig = WTERMSIG(status);
        printf("signal_%d %d %lld %ld\n", sig, -sig, (long long)wall_ns, rss_kb);
    } else {
        int code = WEXITSTATUS(status);
        if (code == 42) printf("oom %d %lld %ld\n", code, (long long)wall_ns, rss_kb);
        else if (code != 0) printf("error_exit_%d %d %lld %ld\n", code, code, (long long)wall_ns, rss_kb);
        else printf("ok 0 %lld %ld\n", (long long)wall_ns, rss_kb);
    }
    return 0;
}
"""

RUNNER_BIN: str | None = None


def build_runner(tmp_dir: Path) -> str:
    src = tmp_dir / "exp_a_runner.c"
    exe = tmp_dir / "exp_a_runner"
    src.write_text(C_RUNNER_SRC, encoding="utf-8", newline="\n")
    run_checked(["gcc", "-O2", str(src), "-o", str(exe)])
    exe.chmod(0o755)
    return str(exe)


def spawn_wait4(exe: str, args: list[str], timeout_s: float) -> dict:
    """Spawn executable through tiny C wait4 wrapper so ru_maxrss is not polluted by Python's RSS."""
    assert RUNNER_BIN is not None
    with tempfile.NamedTemporaryFile(delete=False) as out_f:
        out_path = out_f.name
    try:
        timeout_ms = max(100, int(round(timeout_s * 1000)))
        proc = subprocess.run(
            [RUNNER_BIN, str(timeout_ms), out_path, exe, *args],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            timeout=timeout_s + 15.0,
        )
        if proc.returncode != 0:
            raise RuntimeError(f"exp_a_runner failed ({proc.returncode}): {proc.stderr}")
        parts = proc.stdout.strip().split()
        if len(parts) != 4:
            raise RuntimeError(f"malformed runner output: {proc.stdout!r}")
        status_str, code_str, wall_ns_str, rss_kb_str = parts
        stdout = Path(out_path).read_text(encoding="utf-8", errors="replace")
        exit_code = None if status_str == "timeout" else int(code_str)
        return {
            "status": status_str,
            "exit_code": exit_code,
            "wall_ms": int(wall_ns_str) / 1e6,
            "max_rss_kb": int(rss_kb_str),
            "stdout": stdout,
        }
    finally:
        try:
            os.unlink(out_path)
        except OSError:
            pass


def parse_output(stdout: str, expected_iters: int) -> dict:
    setup_ns = None
    iters = []
    done_chk = None
    for line in stdout.splitlines():
        parts = line.split()
        if not parts:
            continue
        if parts[0] == "SETUP_NS" and len(parts) == 2:
            setup_ns = int(parts[1])
        elif parts[0] == "ITER" and len(parts) == 4:
            iters.append((int(parts[1]), int(parts[2]), int(parts[3])))
        elif parts[0] == "DONE" and len(parts) == 2:
            done_chk = int(parts[1])
    if setup_ns is None or done_chk is None or len(iters) != expected_iters:
        raise ValueError(f"malformed output: setup={setup_ns}, done={done_chk}, got {len(iters)} iters (expected {expected_iters}); raw={stdout[:300]!r}")
    return {
        "setup_ms": setup_ns / 1e6,
        "iter_ms": [dt_ns / 1e6 for _, dt_ns, _ in iters],
        "iter_chk": [chk for _, _, chk in iters],
        "done_chk": done_chk,
    }


def summarize_samples(samples: list[float]) -> dict:
    if not samples:
        return {
            "n": 0, "median": None, "mean": None, "stdev": None,
            "iqr": None, "cv_pct": None, "min": None, "max": None,
            "ci95_lo": None, "ci95_hi": None,
        }
    xs = sorted(samples)
    n = len(xs)
    med = statistics.median(xs)
    mean = statistics.fmean(xs)
    stdev = statistics.stdev(xs) if n >= 2 else 0.0
    cv_pct = (stdev / mean * 100.0) if mean > 0 else 0.0
    if n >= 4:
        q = statistics.quantiles(xs, n=4, method="inclusive")
        iqr = q[2] - q[0]
    else:
        iqr = xs[-1] - xs[0]
    if n >= 3:
        half = 1.96 * math.sqrt(n) / 2.0
        lo_i = max(0, int(math.floor(n / 2.0 - half)))
        hi_i = min(n - 1, int(math.ceil(n / 2.0 + half)) - 1)
        if hi_i < lo_i:
            hi_i = lo_i
        ci_lo, ci_hi = xs[lo_i], xs[hi_i]
    else:
        ci_lo, ci_hi = xs[0], xs[-1]
    return {
        "n": n,
        "median": round(med, 6),
        "mean": round(mean, 6),
        "stdev": round(stdev, 6),
        "iqr": round(iqr, 6),
        "cv_pct": round(cv_pct, 4),
        "min": round(xs[0], 6),
        "max": round(xs[-1], 6),
        "ci95_lo": round(ci_lo, 6),
        "ci95_hi": round(ci_hi, 6),
    }


def pick_tier(max_pilot_s: float) -> dict:
    if max_pilot_s <= 0.15:
        return {"tier": "fast", "n_cold": 30, "sessions": 5, "reps": 6, "warmup": 2}
    if max_pilot_s <= 0.60:
        return {"tier": "medium", "n_cold": 15, "sessions": 5, "reps": 6, "warmup": 1}
    if max_pilot_s <= 2.50:
        return {"tier": "slow", "n_cold": 7, "sessions": 3, "reps": 3, "warmup": 1}
    if max_pilot_s <= 5.00:
        return {"tier": "very_slow", "n_cold": 5, "sessions": 3, "reps": 2, "warmup": 1}
    return {"tier": "ultra_slow", "n_cold": 3, "sessions": 3, "reps": 1, "warmup": 1}


def measure_empty(bin_dir: Path, runs: int, rng: random.Random) -> dict:
    raw = {l: {"wall_ms": [], "max_rss_kb": [], "failures": []} for l in LANGS}
    for r in range(runs + 1):  # round 0 is warmup
        order = LANGS[:]
        rng.shuffle(order)
        for l in order:
            res = spawn_wait4(str(bin_dir / f"empty.{l}"), [], COLD_TIMEOUT_S)
            if r == 0:
                continue
            if res["status"] != "ok":
                raw[l]["failures"].append(res["status"])
            else:
                raw[l]["wall_ms"].append(res["wall_ms"])
                raw[l]["max_rss_kb"].append(float(res["max_rss_kb"]))
    out = {}
    for l in LANGS:
        out[l] = {
            "status": "ok" if raw[l]["wall_ms"] else (raw[l]["failures"][0] if raw[l]["failures"] else "failed"),
            "wall_ms": summarize_samples(raw[l]["wall_ms"]),
            "max_rss_kb": summarize_samples(raw[l]["max_rss_kb"]),
            "raw_wall_ms": [round(x, 6) for x in raw[l]["wall_ms"]],
            "raw_max_rss_kb": [int(x) for x in raw[l]["max_rss_kb"]],
            "failures": raw[l]["failures"],
        }
    return out


def measure_workload_scale(bin_dir: Path, workload: str, num: int, den: int, rng: random.Random, validate_only: bool = False) -> dict:
    slabel = scale_label(num, den)
    meta = workload_meta(workload, num, den)
    t_start = time.perf_counter()

    # Pilot run across all 6 languages to check correctness and pick uniform tier.
    pilot = {}
    max_pilot_s = 0.0
    checksums = {}
    for l in LANGS:
        exe = str(bin_dir / f"{workload}.{l}")
        res = spawn_wait4(exe, [str(num), str(den), "0", "1", str(INPUT_SEED)], PILOT_TIMEOUT_S)
        if res["status"] != "ok":
            pilot[l] = {"status": res["status"], "exit_code": res["exit_code"], "wall_ms": round(res["wall_ms"], 3), "max_rss_kb": res["max_rss_kb"]}
            continue
        try:
            parsed = parse_output(res["stdout"], 1)
        except ValueError as e:
            pilot[l] = {"status": "bad_output", "error": str(e), "wall_ms": round(res["wall_ms"], 3), "max_rss_kb": res["max_rss_kb"]}
            continue
        k_ms = parsed["iter_ms"][0]
        pilot[l] = {
            "status": "ok",
            "kernel_ms": round(k_ms, 6),
            "setup_ms": round(parsed["setup_ms"], 6),
            "wall_ms": round(res["wall_ms"], 6),
            "max_rss_kb": res["max_rss_kb"],
            "checksum": str(parsed["done_chk"]),
        }
        checksums[l] = parsed["done_chk"]
        if res["wall_ms"] / 1000.0 > max_pilot_s:
            max_pilot_s = res["wall_ms"] / 1000.0

    distinct_chks = set(checksums.values())
    checksum_match = len(distinct_chks) == 1 and len(checksums) == len(LANGS)
    ref_chk = next(iter(distinct_chks)) if len(distinct_chks) == 1 else None

    if validate_only:
        tier = {"tier": "validate", "n_cold": 1, "sessions": 1, "reps": 2, "warmup": 1}
    else:
        tier = pick_tier(max_pilot_s)

    print(
        f"  [{workload} @ {slabel}] n_eff={meta['n_eff']} pilot_max={max_pilot_s:.3f}s "
        f"tier={tier['tier']} (cold={tier['n_cold']}, steady={tier['sessions']}x{tier['reps']}) "
        f"chk_match={checksum_match} ({len(distinct_chks)} distinct)",
        flush=True,
    )
    if not checksum_match:
        print(f"    WARNING CHECKSUM DETAILS: { {l: str(v) for l, v in checksums.items()} }", flush=True)

    # Track active languages (those that succeeded in pilot).
    active = [l for l in LANGS if pilot[l]["status"] == "ok"]
    data = {
        l: {
            "cold_wall_ms": [],
            "cold_kernel_ms": [],
            "cold_setup_ms": [],
            "cold_misc_ms": [],
            "cold_rss_kb": [],
            "steady_kernel_ms": [],
            "steady_setup_ms": [],
            "steady_wall_ms": [],
            "steady_rss_kb": [],
            "checksums": set(),
            "failures": [],
        }
        for l in LANGS
    }
    for l in LANGS:
        if pilot[l]["status"] != "ok":
            data[l]["failures"].append(f"pilot:{pilot[l]['status']}")
        else:
            data[l]["checksums"].add(int(pilot[l]["checksum"]))

    # Cold measurements (interleaved randomized order per round).
    for r in range(tier["n_cold"]):
        order = active[:]
        rng.shuffle(order)
        for l in order:
            exe = str(bin_dir / f"{workload}.{l}")
            res = spawn_wait4(exe, [str(num), str(den), "0", "1", str(INPUT_SEED)], COLD_TIMEOUT_S)
            if res["status"] != "ok":
                data[l]["failures"].append(f"cold_{r}:{res['status']}")
                continue
            try:
                parsed = parse_output(res["stdout"], 1)
            except ValueError as e:
                data[l]["failures"].append(f"cold_{r}:bad_output:{e}")
                continue
            k_ms = parsed["iter_ms"][0]
            s_ms = parsed["setup_ms"]
            w_ms = res["wall_ms"]
            data[l]["cold_wall_ms"].append(w_ms)
            data[l]["cold_kernel_ms"].append(k_ms)
            data[l]["cold_setup_ms"].append(s_ms)
            data[l]["cold_misc_ms"].append(w_ms - s_ms - k_ms)
            data[l]["cold_rss_kb"].append(float(res["max_rss_kb"]))
            data[l]["checksums"].add(parsed["done_chk"])
            for c in parsed["iter_chk"]:
                data[l]["checksums"].add(c)

    # Steady-state measurements (interleaved randomized order per session).
    for s in range(tier["sessions"]):
        order = active[:]
        rng.shuffle(order)
        for l in order:
            exe = str(bin_dir / f"{workload}.{l}")
            res = spawn_wait4(
                exe,
                [str(num), str(den), str(tier["warmup"]), str(tier["reps"]), str(INPUT_SEED)],
                STEADY_TIMEOUT_S,
            )
            if res["status"] != "ok":
                data[l]["failures"].append(f"steady_{s}:{res['status']}")
                continue
            try:
                parsed = parse_output(res["stdout"], tier["reps"])
            except ValueError as e:
                data[l]["failures"].append(f"steady_{s}:bad_output:{e}")
                continue
            data[l]["steady_kernel_ms"].extend(parsed["iter_ms"])
            data[l]["steady_setup_ms"].append(parsed["setup_ms"])
            data[l]["steady_wall_ms"].append(res["wall_ms"])
            data[l]["steady_rss_kb"].append(float(res["max_rss_kb"]))
            data[l]["checksums"].add(parsed["done_chk"])
            for c in parsed["iter_chk"]:
                data[l]["checksums"].add(c)

    # Check global checksum agreement across all runs.
    all_chks = {}
    lang_results = {}
    for l in LANGS:
        chks_sorted = sorted(str(c) for c in data[l]["checksums"])
        all_chks[l] = chks_sorted
        if data[l]["steady_kernel_ms"] and data[l]["cold_wall_ms"]:
            status = "ok"
        elif data[l]["failures"]:
            status = data[l]["failures"][0]
        else:
            status = "failed"
        lang_results[l] = {
            "status": status,
            "checksums": chks_sorted,
            "checksum_ok": (len(chks_sorted) == 1 and (ref_chk is None or chks_sorted[0] == str(ref_chk))),
            "cold_wall_ms": summarize_samples(data[l]["cold_wall_ms"]),
            "cold_kernel_ms": summarize_samples(data[l]["cold_kernel_ms"]),
            "cold_setup_ms": summarize_samples(data[l]["cold_setup_ms"]),
            "cold_misc_ms": summarize_samples(data[l]["cold_misc_ms"]),
            "cold_max_rss_kb": summarize_samples(data[l]["cold_rss_kb"]),
            "steady_kernel_ms": summarize_samples(data[l]["steady_kernel_ms"]),
            "steady_setup_ms": summarize_samples(data[l]["steady_setup_ms"]),
            "steady_wall_ms": summarize_samples(data[l]["steady_wall_ms"]),
            "steady_max_rss_kb": summarize_samples(data[l]["steady_rss_kb"]),
            "raw_cold_wall_ms": [round(x, 6) for x in data[l]["cold_wall_ms"]],
            "raw_cold_kernel_ms": [round(x, 6) for x in data[l]["cold_kernel_ms"]],
            "raw_steady_kernel_ms": [round(x, 6) for x in data[l]["steady_kernel_ms"]],
            "raw_steady_max_rss_kb": [int(x) for x in data[l]["steady_rss_kb"]],
            "failures": data[l]["failures"],
        }

    flat_distinct = set()
    for chks in all_chks.values():
        flat_distinct.update(chks)
    all_match = len(flat_distinct) == 1 and all(len(all_chks[l]) == 1 for l in LANGS)

    elapsed_s = time.perf_counter() - t_start
    print(f"    done in {elapsed_s:.1f}s | all_checksums_match={all_match}", flush=True)
    return {
        "workload": workload,
        "scale_label": slabel,
        "scale_num": num,
        "scale_den": den,
        "scale_nominal": num / den,
        "meta": meta,
        "tier": tier,
        "elapsed_s": round(elapsed_s, 3),
        "all_checksums_match": all_match,
        "pilot": pilot,
        "languages": lang_results,
    }


def write_csv_summary(path: Path, records: list[dict], empty_res: dict | None = None):
    fieldnames = [
        "workload", "scale_label", "scale_nominal", "scale_eff", "n_eff", "work_units",
        "lang", "status", "tier", "checksum", "checksum_ok",
        "steady_n", "steady_kernel_median_ms", "steady_kernel_mean_ms", "steady_kernel_stdev_ms",
        "steady_kernel_iqr_ms", "steady_kernel_cv_pct", "steady_kernel_ci95_lo_ms", "steady_kernel_ci95_hi_ms",
        "cold_n", "cold_wall_median_ms", "cold_wall_ci95_lo_ms", "cold_wall_ci95_hi_ms",
        "cold_kernel_median_ms", "cold_setup_median_ms", "cold_misc_median_ms",
        "steady_max_rss_kb_median", "cold_max_rss_kb_median", "failures_count",
    ]
    with path.open("w", encoding="utf-8", newline="") as f:
        w = csv.DictWriter(f, fieldnames=fieldnames)
        w.writeheader()
        if empty_res:
            for l in LANGS:
                e = empty_res[l]
                w.writerow({
                    "workload": "empty", "scale_label": "0x", "scale_nominal": 0, "scale_eff": 0, "n_eff": 0, "work_units": 0,
                    "lang": l, "status": e["status"], "tier": "empty", "checksum": "0", "checksum_ok": True,
                    "steady_n": 0, "steady_kernel_median_ms": "", "steady_kernel_mean_ms": "", "steady_kernel_stdev_ms": "",
                    "steady_kernel_iqr_ms": "", "steady_kernel_cv_pct": "", "steady_kernel_ci95_lo_ms": "", "steady_kernel_ci95_hi_ms": "",
                    "cold_n": e["wall_ms"]["n"], "cold_wall_median_ms": e["wall_ms"]["median"],
                    "cold_wall_ci95_lo_ms": e["wall_ms"]["ci95_lo"], "cold_wall_ci95_hi_ms": e["wall_ms"]["ci95_hi"],
                    "cold_kernel_median_ms": "", "cold_setup_median_ms": "", "cold_misc_median_ms": "",
                    "steady_max_rss_kb_median": "", "cold_max_rss_kb_median": e["max_rss_kb"]["median"],
                    "failures_count": len(e["failures"]),
                })
        for rec in records:
            for l in LANGS:
                lr = rec["languages"][l]
                sk = lr["steady_kernel_ms"]
                cw = lr["cold_wall_ms"]
                ck = lr["cold_kernel_ms"]
                cs = lr["cold_setup_ms"]
                cm = lr["cold_misc_ms"]
                w.writerow({
                    "workload": rec["workload"],
                    "scale_label": rec["scale_label"],
                    "scale_nominal": rec["scale_nominal"],
                    "scale_eff": round(rec["meta"]["scale_eff"], 6),
                    "n_eff": rec["meta"]["n_eff"],
                    "work_units": round(rec["meta"]["work_units"], 3),
                    "lang": l,
                    "status": lr["status"],
                    "tier": rec["tier"]["tier"],
                    "checksum": ",".join(lr["checksums"]),
                    "checksum_ok": lr["checksum_ok"],
                    "steady_n": sk["n"],
                    "steady_kernel_median_ms": sk["median"],
                    "steady_kernel_mean_ms": sk["mean"],
                    "steady_kernel_stdev_ms": sk["stdev"],
                    "steady_kernel_iqr_ms": sk["iqr"],
                    "steady_kernel_cv_pct": sk["cv_pct"],
                    "steady_kernel_ci95_lo_ms": sk["ci95_lo"],
                    "steady_kernel_ci95_hi_ms": sk["ci95_hi"],
                    "cold_n": cw["n"],
                    "cold_wall_median_ms": cw["median"],
                    "cold_wall_ci95_lo_ms": cw["ci95_lo"],
                    "cold_wall_ci95_hi_ms": cw["ci95_hi"],
                    "cold_kernel_median_ms": ck["median"],
                    "cold_setup_median_ms": cs["median"],
                    "cold_misc_median_ms": cm["median"],
                    "steady_max_rss_kb_median": lr["steady_max_rss_kb"]["median"],
                    "cold_max_rss_kb_median": lr["cold_max_rss_kb"]["median"],
                    "failures_count": len(lr["failures"]),
                })


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--phase", choices=["validate", "train", "interp", "extrap"], required=True)
    ap.add_argument("--workloads", nargs="*", default=WORKLOADS)
    ap.add_argument("--pillc", type=Path, default=None, help="Optional pre-built stage-3 Linux pillc path")
    args = ap.parse_args()

    RESULTS_DIR.mkdir(parents=True, exist_ok=True)
    frozen_path = RESULTS_DIR / "frozen_predictions.json"
    frozen_sha = None
    if args.phase in ("interp", "extrap"):
        if not frozen_path.exists():
            raise SystemExit(f"REFUSING to run phase '{args.phase}': {frozen_path} does not exist yet!")
        frozen_sha = sha256_file(frozen_path)
        print(f"Verified frozen_predictions.json sha256={frozen_sha}", flush=True)

    rustc = find_rustc()
    with tempfile.TemporaryDirectory(prefix="pill_exp_a_") as td:
        tmp = Path(td)
        if args.pillc is not None:
            pillc = args.pillc.resolve()
        else:
            pillc = tmp / "pillc"
            print("Bootstrapping stage-3 Linux pillc into temporary directory...", flush=True)
            boot_out = run_checked(["bash", str(REPO_ROOT / ".github/scripts/bootstrap.sh"), "-o", str(pillc)], cwd=REPO_ROOT)
            print(boot_out, flush=True)

        env_info = collect_environment(pillc, rustc)
        print(f"Environment: {env_info['cpu_model']} | {env_info['kernel']} | pillc sha256={env_info['compilers']['pill']['sha256'][:16]}...", flush=True)

        bin_dir = tmp / "bin"
        bin_dir.mkdir()
        global RUNNER_BIN
        RUNNER_BIN = build_runner(tmp)
        print(f"Compiling {1 + len(args.workloads)} workloads x {len(LANGS)} compilers...", flush=True)
        binary_sizes = build_all(pillc, rustc, bin_dir, args.workloads)
        print("All compilations succeeded.", flush=True)

        if args.phase == "validate":
            print("\n=== pillc mir --explain-vec diagnostics ===", flush=True)
            for wl in ("count_bytes", "mat_loop", "matmul", "nbody", "simd_dot"):
                p = subprocess.run(
                    [str(pillc), "mir", "--explain-vec", str(WORKLOAD_DIR / f"{wl}.pill")],
                    stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, cwd=REPO_ROOT
                )
                lines = [ln for ln in p.stdout.splitlines() if ln.startswith("vec @")]
                print(f"[{wl}] exit={p.returncode}, vec_lines={len(lines)}", flush=True)
                for ln in lines[:12]:
                    print("  " + ln, flush=True)

        rng = random.Random(ORDER_SEED + {"validate": 1, "train": 100, "interp": 200, "extrap": 300}[args.phase])

        empty_res = None
        if args.phase in ("validate", "train"):
            e_runs = 3 if args.phase == "validate" else 60
            print(f"\nMeasuring empty ({e_runs} interleaved cold runs per language)...", flush=True)
            empty_res = measure_empty(bin_dir, e_runs, rng)
            for l in LANGS:
                print(f"  empty {l:6s}: wall={empty_res[l]['wall_ms']['median']:.3f} ms  rss={empty_res[l]['max_rss_kb']['median']:.0f} KiB", flush=True)

        scales = PHASE_SCALES[args.phase]
        records = []
        print(f"\n=== Phase: {args.phase} ({len(args.workloads)} workloads x {len(scales)} scales) ===", flush=True)
        for wl in args.workloads:
            for num, den in scales:
                rec = measure_workload_scale(bin_dir, wl, num, den, rng, validate_only=(args.phase == "validate"))
                records.append(rec)

        if args.phase == "validate":
            mismatches = [(r["workload"], r["scale_label"]) for r in records if not r["all_checksums_match"]]
            print("\n=== Validation Summary (1x steady kernel medians vs ms) ===", flush=True)
            print(f"{'workload':14s} {'scale':6s} " + "".join(f"{l:>10s}" for l in LANGS) + "  chk")
            for r in records:
                vals = []
                for l in LANGS:
                    v = r["languages"][l]["steady_kernel_ms"]["median"]
                    vals.append(f"{v:10.3f}" if v is not None else f"{'FAIL':>10s}")
                print(f"{r['workload']:14s} {r['scale_label']:6s} " + "".join(vals) + f"  {'OK' if r['all_checksums_match'] else 'MISMATCH'}")
            if mismatches:
                raise SystemExit(f"VALIDATION FAILED: checksum mismatches in {mismatches}")
            print("VALIDATION PASSED: all 54 binaries compiled, all 64-bit checksums match identically.", flush=True)
            return

        payload = {
            "phase": args.phase,
            "timestamp_utc": dt.datetime.now(dt.timezone.utc).isoformat(),
            "order_seed": ORDER_SEED,
            "input_seed": INPUT_SEED,
            "pillc_sha256": env_info["compilers"]["pill"]["sha256"],
            "frozen_predictions_sha256": frozen_sha,
            "binary_sizes_bytes": binary_sizes,
            "empty": empty_res,
            "records": records,
        }
        out_names = {
            "train": "train_1x_8x",
            "interp": "interp_withheld",
            "extrap": "extrap_large",
        }
        stem = out_names[args.phase]
        json_path = RESULTS_DIR / f"{stem}.json"
        csv_path = RESULTS_DIR / f"{stem}.csv"
        json_path.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8", newline="\n")
        write_csv_summary(csv_path, records, empty_res)
        if args.phase == "train":
            env_path = RESULTS_DIR / "environment.json"
            env_path.write_text(json.dumps(env_info, indent=2) + "\n", encoding="utf-8", newline="\n")
            print(f"Wrote {env_path}", flush=True)
        print(f"Wrote {json_path} and {csv_path}", flush=True)


if __name__ == "__main__":
    main()
