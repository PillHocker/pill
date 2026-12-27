#!/usr/bin/env python3
"""Fit scaling models strictly on {1x, 2x, 4x, 8x} and freeze predictions for Experiment A.

Refuses to run if withheld interpolation (1.5x, 3x, 6x) or extrapolation (16x, 32x)
data appear in the training input. Uses Python 3 standard library only.
"""
import argparse
import csv
import datetime as dt
import hashlib
import json
import math
import sys
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPT_DIR))
from harness import LANGS, RESULTS_DIR, WORKLOADS, scale_label, sha256_file, workload_meta

TRAIN_SCALES_ALLOWED = {1.0, 2.0, 4.0, 8.0}
INTERP_TARGETS = [(3, 2), (3, 1), (6, 1)]
EXTRAP_TARGETS = [(16, 1), (32, 1)]

MODEL_ORDER = ["linear", "nlogn", "n1_5", "quad", "cubic", "power_law"]
THEORETICAL_MODEL = {
    "count_bytes": "linear",
    "arena_graph": "linear",
    "mat_loop": "linear",
    "simd_dot": "linear",
    "http_parse": "linear",
    "qsort": "nlogn",
    "nbody": "quad",
    "matmul": "n1_5",
}


def basis_fn(model: str, x: float, n_eff: float, n_base: float) -> float:
    if model == "linear":
        return x
    if model == "nlogn":
        return x * (math.log2(max(n_eff, 2.0)) / math.log2(max(n_base, 2.0)))
    if model == "n1_5":
        return x ** 1.5
    if model == "quad":
        return x ** 2.0
    if model == "cubic":
        return x ** 3.0
    raise ValueError(f"basis_fn called for {model}")


def fit_wls_affine(fs: list[float], ys: list[float]) -> tuple[float, float]:
    """Relative-error-weighted least squares for y = a + b*f, enforcing a >= 0, b > 0."""
    ws = [1.0 / (y * y) for y in ys]
    s0 = sum(ws)
    s1 = sum(w * f for w, f in zip(ws, fs))
    s2 = sum(w * f * f for w, f in zip(ws, fs))
    t0 = sum(w * y for w, y in zip(ws, ys))
    t1 = sum(w * f * y for w, f, y in zip(ws, fs, ys))
    det = s0 * s2 - s1 * s1
    if det > 1e-30:
        a = (s2 * t0 - s1 * t1) / det
        b = (s0 * t1 - s1 * t0) / det
        if a >= 0.0 and b > 0.0:
            return a, b
    # Fall back to through-origin weighted fit y = b*f.
    b = t1 / s2 if s2 > 0 else 0.0
    return 0.0, max(b, 0.0)


def fit_power_law(xs: list[float], ys: list[float], offset: float = 0.0) -> dict:
    """Log-log OLS on ln(y - offset) = ln(c) + p * ln(x)."""
    use_offset = offset > 0.0 and all(y > offset for y in ys)
    off = offset if use_offset else 0.0
    lxs = [math.log(x) for x in xs]
    lys = [math.log(y - off) for y in ys]
    n = len(lxs)
    mx = sum(lxs) / n
    my = sum(lys) / n
    sxx = sum((lx - mx) ** 2 for lx in lxs)
    sxy = sum((lx - mx) * (ly - my) for lx, ly in zip(lxs, lys))
    p = sxy / sxx if sxx > 1e-30 else 1.0
    ln_c = my - p * mx
    c = math.exp(ln_c)
    return {"model": "power_law", "offset": off, "c": c, "p": p}


def fit_model(model: str, pts: list[dict], n_base: float, empty_offset: float = 0.0) -> dict:
    xs = [p["scale_eff"] for p in pts]
    ns = [p["n_eff"] for p in pts]
    ys = [p["y"] for p in pts]
    if model == "power_law":
        return fit_power_law(xs, ys, offset=empty_offset)
    fs = [basis_fn(model, x, n, n_base) for x, n in zip(xs, ns)]
    a, b = fit_wls_affine(fs, ys)
    return {"model": model, "a": a, "b": b, "n_base": n_base}


def eval_model(params: dict, x: float, n_eff: float) -> float:
    m = params["model"]
    if m == "power_law":
        return params["offset"] + params["c"] * (x ** params["p"])
    f = basis_fn(m, x, n_eff, params["n_base"])
    return params["a"] + params["b"] * f


def rel_err_pct(pred: float, actual: float) -> float:
    return abs(pred - actual) / actual * 100.0


def evaluate_candidate(model: str, pts: list[dict], n_base: float, empty_offset: float) -> dict:
    params = fit_model(model, pts, n_base, empty_offset)
    train_errs = [rel_err_pct(eval_model(params, p["scale_eff"], p["n_eff"]), p["y"]) for p in pts]
    train_mape = sum(train_errs) / len(train_errs)

    # Interior LOOCV: hold out 2x and 4x separately.
    loocv_errs = []
    for hold_nom in (2.0, 4.0):
        tr = [p for p in pts if abs(p["scale_nominal"] - hold_nom) > 1e-9]
        ho = [p for p in pts if abs(p["scale_nominal"] - hold_nom) <= 1e-9]
        if len(tr) >= 2 and len(ho) == 1:
            pm = fit_model(model, tr, n_base, empty_offset)
            pred = eval_model(pm, ho[0]["scale_eff"], ho[0]["n_eff"])
            loocv_errs.append(rel_err_pct(pred, ho[0]["y"]))
    loocv_interp_mape = sum(loocv_errs) / len(loocv_errs) if loocv_errs else train_mape

    # Holdout-8x extrapolation: fit on {1x, 2x, 4x}, predict 8x.
    tr8 = [p for p in pts if p["scale_nominal"] < 7.5]
    ho8 = [p for p in pts if abs(p["scale_nominal"] - 8.0) <= 1e-9]
    if len(tr8) >= 2 and len(ho8) == 1:
        pm8 = fit_model(model, tr8, n_base, empty_offset)
        pred8 = eval_model(pm8, ho8[0]["scale_eff"], ho8[0]["n_eff"])
        holdout_8x_err = rel_err_pct(pred8, ho8[0]["y"])
    else:
        holdout_8x_err = train_mape

    score = 0.5 * loocv_interp_mape + 0.5 * holdout_8x_err
    return {
        "params": params,
        "train_mape_pct": round(train_mape, 4),
        "loocv_interp_mape_pct": round(loocv_interp_mape, 4),
        "holdout_8x_err_pct": round(holdout_8x_err, 4),
        "score_pct": round(score, 4),
    }


def select_best_model(cands: dict) -> str:
    min_score = min(cands[m]["score_pct"] for m in MODEL_ORDER)
    for m in MODEL_ORDER:
        if cands[m]["score_pct"] <= min_score + 1.0:
            return m
    return min(MODEL_ORDER, key=lambda m: cands[m]["score_pct"])


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--train-json", type=Path, default=RESULTS_DIR / "train_1x_8x.json")
    ap.add_argument("--out-json", type=Path, default=RESULTS_DIR / "frozen_predictions.json")
    ap.add_argument("--out-csv", type=Path, default=RESULTS_DIR / "frozen_predictions.csv")
    ap.add_argument("--force", action="store_true", help="Allow overwriting an existing frozen prediction file")
    args = ap.parse_args()

    if args.out_json.exists() and not args.force:
        raise SystemExit(f"REFUSING to overwrite existing frozen predictions: {args.out_json}")

    train = json.loads(args.train_json.read_text(encoding="utf-8"))
    seen_scales = {round(r["scale_nominal"], 6) for r in train["records"]}
    extra = seen_scales - TRAIN_SCALES_ALLOWED
    if extra:
        raise SystemExit(f"REFUSING to fit: unexpected non-training scales found in {args.train_json}: {sorted(extra)}")
    missing = TRAIN_SCALES_ALLOWED - seen_scales
    if missing:
        raise SystemExit(f"Missing required training scales in {args.train_json}: {sorted(missing)}")

    train_sha = sha256_file(args.train_json)
    empty = train.get("empty") or {}

    # Organize training points by (workload, lang, metric).
    by_wl = {wl: [] for wl in WORKLOADS}
    for r in train["records"]:
        if r["workload"] in by_wl:
            by_wl[r["workload"]].append(r)
    for wl in WORKLOADS:
        by_wl[wl].sort(key=lambda r: r["scale_nominal"])

    metrics = {
        "steady_kernel_ms": lambda lr: lr["steady_kernel_ms"]["median"],
        "cold_wall_ms": lambda lr: lr["cold_wall_ms"]["median"],
    }

    models_out = {}
    predictions_out = {}
    csv_rows = []
    target_specs = [("interp", n, d) for n, d in INTERP_TARGETS] + [("extrap", n, d) for n, d in EXTRAP_TARGETS]

    for wl in WORKLOADS:
        recs = by_wl[wl]
        if len(recs) != 4:
            raise SystemExit(f"Expected 4 training records for {wl}, got {len(recs)}")
        base_meta = workload_meta(wl, 1, 1)
        n_base = float(base_meta["n_eff"])
        theo_model = THEORETICAL_MODEL[wl]

        models_out[wl] = {}
        predictions_out[wl] = {}

        for metric_name, getter in metrics.items():
            models_out[wl][metric_name] = {}
            predictions_out[wl][metric_name] = {}

            for lang in LANGS:
                pts = []
                for r in recs:
                    lr = r["languages"][lang]
                    y = getter(lr)
                    if lr["status"] != "ok" or y is None or y <= 0:
                        continue
                    pts.append({
                        "scale_label": r["scale_label"],
                        "scale_nominal": r["scale_nominal"],
                        "scale_eff": r["meta"]["scale_eff"],
                        "n_eff": float(r["meta"]["n_eff"]),
                        "y": float(y),
                    })
                if len(pts) < 3:
                    raise SystemExit(f"Insufficient valid training points for {wl}/{metric_name}/{lang}: {len(pts)}")

                empty_off = 0.0
                if metric_name == "cold_wall_ms" and lang in empty and empty[lang]["wall_ms"]["median"]:
                    empty_off = float(empty[lang]["wall_ms"]["median"])

                cands = {}
                for m in MODEL_ORDER:
                    cands[m] = evaluate_candidate(m, pts, n_base, empty_off)
                sel = select_best_model(cands)

                models_out[wl][metric_name][lang] = {
                    "theoretical_model": theo_model,
                    "selected_model": sel,
                    "empty_offset_ms": round(empty_off, 6),
                    "candidates": cands,
                }

                # Generate predictions for all 6 models + selected_model + theoretical_model.
                lang_preds = {}
                for kind, num, den in target_specs:
                    slabel = scale_label(num, den)
                    meta_t = workload_meta(wl, num, den)
                    x_t = meta_t["scale_eff"]
                    n_t = float(meta_t["n_eff"])
                    all_m = {}
                    for m in MODEL_ORDER:
                        all_m[m] = round(eval_model(cands[m]["params"], x_t, n_t), 6)
                    sel_pred = all_m[sel]
                    theo_pred = all_m[theo_model]
                    lang_preds[slabel] = {
                        "kind": kind,
                        "scale_num": num,
                        "scale_den": den,
                        "scale_nominal": num / den,
                        "scale_eff": round(x_t, 6),
                        "n_eff": meta_t["n_eff"],
                        "selected_model": sel,
                        "selected_pred_ms": sel_pred,
                        "theoretical_model": theo_model,
                        "theoretical_pred_ms": theo_pred,
                        "all_models_pred_ms": all_m,
                    }
                    csv_rows.append({
                        "workload": wl,
                        "metric": metric_name,
                        "lang": lang,
                        "kind": kind,
                        "scale_label": slabel,
                        "scale_nominal": num / den,
                        "scale_eff": round(x_t, 6),
                        "n_eff": meta_t["n_eff"],
                        "selected_model": sel,
                        "selected_pred_ms": sel_pred,
                        "theoretical_model": theo_model,
                        "theoretical_pred_ms": theo_pred,
                        **{f"pred_{m}_ms": all_m[m] for m in MODEL_ORDER},
                    })
                predictions_out[wl][metric_name][lang] = lang_preds

    # Derive predicted relative speedups (other / pill) strictly from independent time predictions.
    derived_speedups = {}
    for wl in WORKLOADS:
        derived_speedups[wl] = {}
        for metric_name in metrics:
            derived_speedups[wl][metric_name] = {}
            for _, num, den in target_specs:
                slabel = scale_label(num, den)
                pill_sel = predictions_out[wl][metric_name]["pill"][slabel]["selected_pred_ms"]
                pill_theo = predictions_out[wl][metric_name]["pill"][slabel]["theoretical_pred_ms"]
                derived_speedups[wl][metric_name][slabel] = {
                    "selected_other_over_pill": {
                        l: round(predictions_out[wl][metric_name][l][slabel]["selected_pred_ms"] / pill_sel, 6)
                        for l in LANGS if l != "pill"
                    },
                    "theoretical_other_over_pill": {
                        l: round(predictions_out[wl][metric_name][l][slabel]["theoretical_pred_ms"] / pill_theo, 6)
                        for l in LANGS if l != "pill"
                    },
                }

    payload = {
        "schema_version": 1,
        "frozen_utc": dt.datetime.now(dt.timezone.utc).isoformat(),
        "train_json": args.train_json.name,
        "train_sha256": train_sha,
        "train_scales": [1, 2, 4, 8],
        "interp_targets": [scale_label(n, d) for n, d in INTERP_TARGETS],
        "extrap_targets": [scale_label(n, d) for n, d in EXTRAP_TARGETS],
        "selection_rule": "argmin(0.5 * loocv_interp_mape + 0.5 * holdout_8x_err), tie-break simpler model within 1.0 percentage point",
        "model_simplicity_order": MODEL_ORDER,
        "models": models_out,
        "predictions": predictions_out,
        "derived_speedups_other_over_pill": derived_speedups,
    }
    canon = json.dumps(payload, sort_keys=True, separators=(",", ":")).encode("utf-8")
    payload["payload_sha256"] = hashlib.sha256(canon).hexdigest()

    args.out_json.parent.mkdir(parents=True, exist_ok=True)
    args.out_json.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8", newline="\n")

    fieldnames = [
        "workload", "metric", "lang", "kind", "scale_label", "scale_nominal", "scale_eff", "n_eff",
        "selected_model", "selected_pred_ms", "theoretical_model", "theoretical_pred_ms",
        *[f"pred_{m}_ms" for m in MODEL_ORDER],
    ]
    with args.out_csv.open("w", encoding="utf-8", newline="") as f:
        w = csv.DictWriter(f, fieldnames=fieldnames)
        w.writeheader()
        w.writerows(csv_rows)

    file_sha = sha256_file(args.out_json)
    print(f"FROZEN predictions written to {args.out_json} (sha256={file_sha})")
    print(f"CSV written to {args.out_csv} ({len(csv_rows)} rows)")
    print("\nSelected models (steady_kernel_ms):")
    print(f"{'workload':14s} {'theo':8s} " + "".join(f"{l:>11s}" for l in LANGS))
    for wl in WORKLOADS:
        row = [models_out[wl]["steady_kernel_ms"][l]["selected_model"] for l in LANGS]
        print(f"{wl:14s} {THEORETICAL_MODEL[wl]:8s} " + "".join(f"{m:>11s}" for m in row))


if __name__ == "__main__":
    main()
