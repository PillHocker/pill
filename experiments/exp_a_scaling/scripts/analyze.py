#!/usr/bin/env python3
"""Merge Experiment A phases, verify prediction freezing, and compute full statistics."""
import csv
import hashlib
import json
import math
import random
import statistics
import sys
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPT_DIR))
from harness import LANGS, RESULTS_DIR, WORKLOADS, sha256_file

COMPETITORS = [l for l in LANGS if l != "pill"]
MODEL_ORDER = ["linear", "nlogn", "n1_5", "quad", "cubic", "power_law"]


def bootstrap_ratio_ci(samples_other: list[float], samples_pill: list[float], rng: random.Random, iters: int = 1000) -> tuple[float | None, float | None]:
    if not samples_other or not samples_pill:
        return None, None
    no = len(samples_other)
    np_ = len(samples_pill)
    ratios = []
    for _ in range(iters):
        mo = statistics.median(samples_other[rng.randrange(no)] for _ in range(no))
        mp = statistics.median(samples_pill[rng.randrange(np_)] for _ in range(np_))
        if mp > 0:
            ratios.append(mo / mp)
    if not ratios:
        return None, None
    ratios.sort()
    lo = ratios[max(0, int(0.025 * len(ratios)))]
    hi = ratios[min(len(ratios) - 1, int(0.975 * len(ratios)))]
    return round(lo, 6), round(hi, 6)


def seg_exponent(x1: float, y1: float, x2: float, y2: float) -> float | None:
    if x1 <= 0 or x2 <= 0 or y1 <= 0 or y2 <= 0 or abs(x2 - x1) < 1e-12:
        return None
    return round(math.log(y2 / y1) / math.log(x2 / x1), 4)


def verify_freeze(frozen_path: Path, train_path: Path, interp: dict, extrap: dict, train: dict) -> dict:
    frozen = json.loads(frozen_path.read_text(encoding="utf-8"))
    recorded_payload_sha = frozen.get("payload_sha256")
    copy_for_hash = {k: v for k, v in frozen.items() if k != "payload_sha256"}
    canon = json.dumps(copy_for_hash, sort_keys=True, separators=(",", ":")).encode("utf-8")
    actual_payload_sha = hashlib.sha256(canon).hexdigest()
    frozen_file_sha = sha256_file(frozen_path)
    train_file_sha = sha256_file(train_path)

    checks = {
        "payload_sha256_valid": (recorded_payload_sha == actual_payload_sha),
        "train_sha256_matches": (frozen.get("train_sha256") == train_file_sha),
        "interp_saw_same_frozen_sha": (interp.get("frozen_predictions_sha256") == frozen_file_sha),
        "extrap_saw_same_frozen_sha": (extrap.get("frozen_predictions_sha256") == frozen_file_sha),
        "frozen_before_interp": (frozen["frozen_utc"] < interp["timestamp_utc"]),
        "frozen_before_extrap": (frozen["frozen_utc"] < extrap["timestamp_utc"]),
        "pillc_sha256_consistent": (train["pillc_sha256"] == interp["pillc_sha256"] == extrap["pillc_sha256"]),
        "frozen_file_sha256": frozen_file_sha,
        "frozen_utc": frozen["frozen_utc"],
        "train_utc": train["timestamp_utc"],
        "interp_utc": interp["timestamp_utc"],
        "extrap_utc": extrap["timestamp_utc"],
    }
    return checks


def main():
    env_path = RESULTS_DIR / "environment.json"
    train_path = RESULTS_DIR / "train_1x_8x.json"
    frozen_path = RESULTS_DIR / "frozen_predictions.json"
    interp_path = RESULTS_DIR / "interp_withheld.json"
    extrap_path = RESULTS_DIR / "extrap_large.json"

    env = json.loads(env_path.read_text(encoding="utf-8"))
    train = json.loads(train_path.read_text(encoding="utf-8"))
    frozen = json.loads(frozen_path.read_text(encoding="utf-8"))
    interp = json.loads(interp_path.read_text(encoding="utf-8"))
    extrap = json.loads(extrap_path.read_text(encoding="utf-8"))

    integrity = verify_freeze(frozen_path, train_path, interp, extrap, train)
    print("Integrity audit:", json.dumps({k: v for k, v in integrity.items() if isinstance(v, bool)}))

    rng = random.Random(20261227)

    # Index all measured records by (workload, scale_label).
    by_wl = {wl: [] for wl in WORKLOADS}
    for src_name, blob in (("train", train), ("interp", interp), ("extrap", extrap)):
        for rec in blob["records"]:
            rec_copy = dict(rec)
            rec_copy["phase"] = src_name
            by_wl[rec["workload"]].append(rec_copy)
    for wl in WORKLOADS:
        by_wl[wl].sort(key=lambda r: r["scale_nominal"])

    workloads_summary = {}
    error_rows = []
    speedup_err_rows = []

    for wl in WORKLOADS:
        recs = by_wl[wl]
        by_scale = {r["scale_label"]: r for r in recs}
        series = []
        crossovers = {}
        exponents = {}

        for r in recs:
            sl = r["scale_label"]
            wu = r["meta"]["work_units"]
            lang_s = {}
            for l in LANGS:
                lr = r["languages"][l]
                sk = lr["steady_kernel_ms"]["median"]
                cw = lr["cold_wall_ms"]["median"]
                ck = lr["cold_kernel_ms"]["median"]
                cs = lr["cold_setup_ms"]["median"]
                rss_s = lr["steady_max_rss_kb"]["median"]
                rss_c = lr["cold_max_rss_kb"]["median"]
                norm_ns = (sk * 1e6 / wu) if (sk is not None and wu > 0) else None
                startup_overhead_ms = (cw - ck) if (cw is not None and ck is not None) else None
                startup_share_pct = (startup_overhead_ms / cw * 100.0) if (startup_overhead_ms is not None and cw and cw > 0) else None
                lang_s[l] = {
                    "status": lr["status"],
                    "checksum_ok": lr["checksum_ok"],
                    "steady_n": lr["steady_kernel_ms"]["n"],
                    "steady_kernel_ms": lr["steady_kernel_ms"],
                    "cold_n": lr["cold_wall_ms"]["n"],
                    "cold_wall_ms": lr["cold_wall_ms"],
                    "cold_kernel_ms": ck,
                    "cold_setup_ms": cs,
                    "cold_nonkernel_ms": round(startup_overhead_ms, 6) if startup_overhead_ms is not None else None,
                    "cold_nonkernel_pct": round(startup_share_pct, 3) if startup_share_pct is not None else None,
                    "norm_ns_per_unit": round(norm_ns, 6) if norm_ns is not None else None,
                    "steady_rss_mib": round(rss_s / 1024.0, 3) if rss_s is not None else None,
                    "cold_rss_mib": round(rss_c / 1024.0, 3) if rss_c is not None else None,
                    "failures": lr["failures"],
                }

            # Measured relative speedups (other / pill; > 1 means Pill is faster).
            speedups_steady = {}
            speedups_cold = {}
            pill_lr = r["languages"]["pill"]
            pill_sk = pill_lr["steady_kernel_ms"]["median"]
            pill_cw = pill_lr["cold_wall_ms"]["median"]
            for other in COMPETITORS:
                olr = r["languages"][other]
                osk = olr["steady_kernel_ms"]["median"]
                ocw = olr["cold_wall_ms"]["median"]
                if pill_sk and osk and pill_sk > 0:
                    lo, hi = bootstrap_ratio_ci(olr["raw_steady_kernel_ms"], pill_lr["raw_steady_kernel_ms"], rng)
                    speedups_steady[other] = {
                        "ratio": round(osk / pill_sk, 6),
                        "ci95_lo": lo,
                        "ci95_hi": hi,
                    }
                else:
                    speedups_steady[other] = {"ratio": None, "ci95_lo": None, "ci95_hi": None}
                if pill_cw and ocw and pill_cw > 0:
                    lo, hi = bootstrap_ratio_ci(olr["raw_cold_wall_ms"], pill_lr["raw_cold_wall_ms"], rng)
                    speedups_cold[other] = {
                        "ratio": round(ocw / pill_cw, 6),
                        "ci95_lo": lo,
                        "ci95_hi": hi,
                    }
                else:
                    speedups_cold[other] = {"ratio": None, "ci95_lo": None, "ci95_hi": None}

            series.append({
                "phase": r["phase"],
                "scale_label": sl,
                "scale_nominal": r["scale_nominal"],
                "scale_eff": r["meta"]["scale_eff"],
                "n_eff": r["meta"]["n_eff"],
                "work_units": wu,
                "bytes_alloc": r["meta"]["bytes_alloc"],
                "tier": r["tier"]["tier"],
                "all_checksums_match": r["all_checksums_match"],
                "languages": lang_s,
                "speedup_steady_other_over_pill": speedups_steady,
                "speedup_cold_other_over_pill": speedups_cold,
            })

        # Crossover detection on steady_kernel_ms.
        for other in COMPETITORS:
            states = []
            flips = []
            prev = None
            for pt in series:
                ratio = pt["speedup_steady_other_over_pill"][other]["ratio"]
                if ratio is None:
                    st = "missing"
                elif ratio > 1.03:
                    st = "pill_faster"
                elif ratio < 0.97:
                    st = "pill_slower"
                else:
                    st = "tie_within_3pct"
                states.append({"scale": pt["scale_label"], "ratio": ratio, "state": st})
                if prev is not None and st != "missing" and prev["state"] != "missing" and st != prev["state"]:
                    flips.append(f"{prev['scale']}({prev['state']})->{pt['scale_label']}({st})")
                prev = {"scale": pt["scale_label"], "state": st}
            crossovers[other] = {"states": states, "flips": flips}

        # Sub-range empirical scaling exponents (steady_kernel_ms).
        for l in LANGS:
            exps = {}
            for a, b in (("1x", "4x"), ("4x", "8x"), ("8x", "16x"), ("16x", "32x"), ("8x", "32x"), ("1x", "32x")):
                if a in by_scale and b in by_scale:
                    ya = by_scale[a]["languages"][l]["steady_kernel_ms"]["median"]
                    yb = by_scale[b]["languages"][l]["steady_kernel_ms"]["median"]
                    xa = by_scale[a]["meta"]["scale_eff"]
                    xb = by_scale[b]["meta"]["scale_eff"]
                    exps[f"{a}_to_{b}"] = seg_exponent(xa, ya, xb, yb) if (ya and yb) else None
            exponents[l] = exps

        # Prediction errors for withheld interp and extrap scales.
        for metric_name, val_fn in (
            ("steady_kernel_ms", lambda lr: lr["steady_kernel_ms"]["median"]),
            ("cold_wall_ms", lambda lr: lr["cold_wall_ms"]["median"]),
        ):
            for l in LANGS:
                lpreds = frozen["predictions"][wl][metric_name][l]
                for sl, pinfo in lpreds.items():
                    if sl not in by_scale:
                        continue
                    lr = by_scale[sl]["languages"][l]
                    actual = val_fn(lr)
                    if actual is None or actual <= 0:
                        error_rows.append({
                            "workload": wl, "metric": metric_name, "lang": l,
                            "kind": pinfo["kind"], "scale_label": sl, "scale_nominal": pinfo["scale_nominal"],
                            "model_role": "selected", "model_name": pinfo["selected_model"],
                            "predicted_ms": pinfo["selected_pred_ms"], "actual_ms": "",
                            "signed_error_ms": "", "abs_error_ms": "", "rel_error_pct": "",
                            "status": lr["status"],
                        })
                        continue
                    for role, mname, pred in (
                        ("selected", pinfo["selected_model"], pinfo["selected_pred_ms"]),
                        ("theoretical", pinfo["theoretical_model"], pinfo["theoretical_pred_ms"]),
                        *((f"cand_{m}", m, pinfo["all_models_pred_ms"][m]) for m in MODEL_ORDER),
                    ):
                        signed = pred - actual
                        abse = abs(signed)
                        rele = abse / actual * 100.0
                        error_rows.append({
                            "workload": wl, "metric": metric_name, "lang": l,
                            "kind": pinfo["kind"], "scale_label": sl, "scale_nominal": pinfo["scale_nominal"],
                            "model_role": role, "model_name": mname,
                            "predicted_ms": round(pred, 6), "actual_ms": round(actual, 6),
                            "signed_error_ms": round(signed, 6), "abs_error_ms": round(abse, 6),
                            "rel_error_pct": round(rele, 4), "status": "ok",
                        })

            # Speedup prediction error (derived from independent predictions).
            for sl, sp_info in frozen["derived_speedups_other_over_pill"][wl][metric_name].items():
                if sl not in by_scale:
                    continue
                kind = frozen["predictions"][wl][metric_name]["pill"][sl]["kind"]
                pill_act = val_fn(by_scale[sl]["languages"]["pill"])
                for other in COMPETITORS:
                    other_act = val_fn(by_scale[sl]["languages"][other])
                    if not pill_act or not other_act:
                        continue
                    actual_r = other_act / pill_act
                    for role_key, sp_map in (
                        ("selected", sp_info["selected_other_over_pill"]),
                        ("theoretical", sp_info["theoretical_other_over_pill"]),
                    ):
                        pred_r = sp_map[other]
                        speedup_err_rows.append({
                            "workload": wl, "metric": metric_name, "other": other, "kind": kind,
                            "scale_label": sl, "model_role": role_key,
                            "pred_ratio": pred_r, "actual_ratio": round(actual_r, 6),
                            "abs_err": round(abs(pred_r - actual_r), 6),
                            "rel_err_pct": round(abs(pred_r - actual_r) / actual_r * 100.0, 4),
                        })

        workloads_summary[wl] = {
            "theoretical_model": frozen["models"][wl]["steady_kernel_ms"]["pill"]["theoretical_model"],
            "selected_models_steady": {l: frozen["models"][wl]["steady_kernel_ms"][l]["selected_model"] for l in LANGS},
            "selected_models_cold": {l: frozen["models"][wl]["cold_wall_ms"][l]["selected_model"] for l in LANGS},
            "unit_label": recs[0]["meta"]["unit_label"],
            "series": series,
            "crossovers_steady": crossovers,
            "empirical_exponents_steady": exponents,
        }

    # Aggregate error stats.
    def agg_errs(kind: str, role: str, metric: str = "steady_kernel_ms") -> dict:
        vals = [r["rel_error_pct"] for r in error_rows if r["kind"] == kind and r["model_role"] == role and r["metric"] == metric and r["status"] == "ok"]
        if not vals:
            return {"count": 0}
        return {
            "count": len(vals),
            "median_rel_err_pct": round(statistics.median(vals), 3),
            "mean_rel_err_pct": round(statistics.fmean(vals), 3),
            "p90_rel_err_pct": round(sorted(vals)[min(len(vals) - 1, int(0.9 * len(vals)))], 3),
            "max_rel_err_pct": round(max(vals), 3),
        }

    aggregate_errors = {}
    for metric in ("steady_kernel_ms", "cold_wall_ms"):
        aggregate_errors[metric] = {}
        for kind in ("interp", "extrap"):
            aggregate_errors[metric][kind] = {
                role: agg_errs(kind, role, metric)
                for role in ("selected", "theoretical", *[f"cand_{m}" for m in MODEL_ORDER])
            }

    # Per-workload aggregate errors (steady, selected & theoretical).
    per_wl_errors = {}
    for wl in WORKLOADS:
        per_wl_errors[wl] = {}
        for kind in ("interp", "extrap"):
            per_wl_errors[wl][kind] = {}
            for role in ("selected", "theoretical"):
                vals = [r["rel_error_pct"] for r in error_rows if r["workload"] == wl and r["kind"] == kind and r["model_role"] == role and r["metric"] == "steady_kernel_ms" and r["status"] == "ok"]
                abs_vals = [r["abs_error_ms"] for r in error_rows if r["workload"] == wl and r["kind"] == kind and r["model_role"] == role and r["metric"] == "steady_kernel_ms" and r["status"] == "ok"]
                per_wl_errors[wl][kind][role] = {
                    "median_rel_err_pct": round(statistics.median(vals), 3) if vals else None,
                    "mean_rel_err_pct": round(statistics.fmean(vals), 3) if vals else None,
                    "max_rel_err_pct": round(max(vals), 3) if vals else None,
                    "median_abs_err_ms": round(statistics.median(abs_vals), 3) if abs_vals else None,
                    "max_abs_err_ms": round(max(abs_vals), 3) if abs_vals else None,
                }

    # Check if any run failed or had checksum mismatch.
    anomalies = []
    for wl in WORKLOADS:
        for pt in workloads_summary[wl]["series"]:
            if not pt["all_checksums_match"]:
                anomalies.append(f"checksum_mismatch:{wl}@{pt['scale_label']}")
            for l in LANGS:
                st = pt["languages"][l]["status"]
                if st != "ok":
                    anomalies.append(f"status:{wl}@{pt['scale_label']}:{l}={st}")

    combined = {
        "environment": env,
        "integrity_audit": integrity,
        "anomalies": anomalies,
        "empty": train["empty"],
        "binary_sizes_bytes": train["binary_sizes_bytes"],
        "workloads": workloads_summary,
        "aggregate_prediction_errors": aggregate_errors,
        "per_workload_prediction_errors_steady": per_wl_errors,
        "prediction_errors": error_rows,
        "speedup_prediction_errors": speedup_err_rows,
    }

    out_json = RESULTS_DIR / "combined_summary.json"
    out_csv = RESULTS_DIR / "prediction_errors.csv"
    out_json.write_text(json.dumps(combined, indent=2) + "\n", encoding="utf-8", newline="\n")

    fieldnames = [
        "workload", "metric", "lang", "kind", "scale_label", "scale_nominal",
        "model_role", "model_name", "predicted_ms", "actual_ms",
        "signed_error_ms", "abs_error_ms", "rel_error_pct", "status",
    ]
    with out_csv.open("w", encoding="utf-8", newline="") as f:
        w = csv.DictWriter(f, fieldnames=fieldnames)
        w.writeheader()
        w.writerows(error_rows)

    print(f"Wrote {out_json} and {out_csv} ({len(error_rows)} rows)")
    print("Anomalies:", anomalies if anomalies else "none")
    print("\nAggregate steady_kernel_ms relative errors (%):")
    for kind in ("interp", "extrap"):
        s = aggregate_errors["steady_kernel_ms"][kind]["selected"]
        t = aggregate_errors["steady_kernel_ms"][kind]["theoretical"]
        print(f"  {kind:6s} selected   : median={s['median_rel_err_pct']:.2f}%  mean={s['mean_rel_err_pct']:.2f}%  p90={s['p90_rel_err_pct']:.2f}%  max={s['max_rel_err_pct']:.2f}%")
        print(f"  {kind:6s} theoretical: median={t['median_rel_err_pct']:.2f}%  mean={t['mean_rel_err_pct']:.2f}%  p90={t['p90_rel_err_pct']:.2f}%  max={t['max_rel_err_pct']:.2f}%")


if __name__ == "__main__":
    main()
