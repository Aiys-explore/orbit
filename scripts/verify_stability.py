"""Check completed local logs. A missing shutdown, partial soak or wrong EXE is a failure."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import statistics


def require(ok, message):
    if not ok:
        raise ValueError(message)


def panel(folder, digest, rapid, minimum):
    report = json.loads((folder / "summary.json").read_text(encoding="utf-8"))
    require(report["exe_sha256"] == digest, "unexpected panel build")
    require(report["owners"] == ["child"] and report["rapid"] == rapid and report["refocus"], "wrong panel mode")
    require(report["cycles"] >= minimum, "short panel run")
    require(report["exit_panels"] == report["exit_processes"] == 0 and report["port_released"], "failed shutdown")
    if rapid:
        require(report["crash_parent"] and report["daemon_exit_code"] == 93 and report["worker_exit_code"] == 0,
                "missing abnormal parent exit")
        require(report["prior_worker_live"] > 0, "rapid test never overlapped teardown")
    else:
        require(not report["crash_parent"] and report["daemon_exit_code"] == 0, "unexpected exit")
        require(any(r["idle_s"] >= 90 for r in report["idle"]), "short idle check")
    rows = [json.loads(s) for s in (folder / "samples.jsonl").read_text(encoding="utf-8").splitlines()]
    active = [r for r in rows if r["state"] == "open"]
    closed = [r for r in rows if r["state"] == "closed"]
    for samples in (active, closed):
        require([r["cycle"] for r in samples] == list(range(1, report["cycles"] + 1)), "incomplete cycle list")
    require(all(r["panels"] == 1 and r["webview_processes"] > 0 for r in active), "missing native window")
    require(all(r["panels"] == 0 for r in closed), "panel survived close")
    # Rapid reopen deliberately overlaps browser shutdown until the last close.
    drained = [r for r in rows if r["state"] in ("idle", "settled") or
               (r["state"] == "closed" and (not rapid or r["cycle"] == len(closed)))]
    require(drained and all(r["children"] == r["panels"] == r["objects"].get("Process", 0) == 0
                            for r in drained), "browser or Process handle still present")
    def metrics(row):
        return [row["handles"], row["gdi"], row["user"], round(row["private_bytes"]/2**20, 2),
                round(row["working_bytes"]/2**20, 2)]
    return {"cycles": len(closed), "drained_samples": len(drained),
            "teardown_overlap": report["prior_worker_live"], "empty_ms": report["job_empty_ms"],
            "worker_exit_ms": report["worker_exit_ms"], "max_reopen_gap_ms": report["max_reopen_gap_ms"],
            "warm_5": metrics(closed[4]), "last_20_handle_range": bounds([r["handles"] for r in closed[-20:]]),
            "last": metrics(closed[-1]), "after_idle": metrics(drained[-1])}


def bounds(values):
    return [min(values), max(values)]


def resident(log, minimum, digest=None):
    raw = log.read_text(encoding="utf-8-sig").strip()
    if digest is not None:
        # For soaks started before the runner printed a digest, use the
        # independently captured hash of its live child process.
        hashes = re.findall(r"^exe_sha256 ([a-f0-9]{64})$", raw, flags=re.M)
        if not hashes:
            identity = log.with_suffix(".identity.json")
            require(identity.is_file(), "missing soak build identity")
            hashes = [json.loads(identity.read_text(encoding="utf-8-sig"))["exe_sha256"]]
        require(hashes == [digest], "unexpected soak build")
    require(raw.endswith("daemon exited, port released"), "missing soak exit")
    require("10-client synthetic inventory" in raw and "40 synthetic sessions, 4000 events" in raw,
            "unexpected fixture")
    metrics = []
    for line in raw.splitlines():
        if not line.startswith("elapsed "):
            continue
        m = re.match(r"elapsed ([\d.]+)s CPU ([\d.]+)% working ([\d.]+) MiB peak ([\d.]+) commit ([\d.]+)"
                     r" \[(\d+), (\d+), (\d+)\]", line)
        require(m, "invalid soak sample")
        row = dict(zip(("elapsed", "cpu", "working", "peak", "commit", "handles", "gdi", "user"), map(float,m.groups())))
        for field in ("exe-zero", "private"):
            value = re.search(r"\b"+field+r"=([\d.]+)", line)
            require(value, "missing page attribution")
            row[field] = float(value[1])
        metrics.append(row)
    require(len(metrics) > 3 and metrics[-1]["elapsed"] >= minimum, "short soak")
    require(metrics[0]["elapsed"] <= 5 and
            all(0 < b["elapsed"] - a["elapsed"] <= 150 for a,b in zip(metrics,metrics[1:])), "missing sample interval")
    warm = [x for x in metrics if x["elapsed"] >= 600]
    require(len(warm) >= 10, "insufficient post-warmup data")
    fields = ("working","commit","private","exe-zero","handles","gdi","user")
    return {"samples": len(metrics), "last": metrics[-1],
            "after_10_minutes": {k:bounds([r[k] for r in warm]) for k in fields},
            "last_minus_first_5_sample_medians": {
                k:round(statistics.median(r[k] for r in warm[-5:]) -
                        statistics.median(r[k] for r in warm[:5]), 2) for k in fields}}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ("exe", "normal", "rapid", "residency"):
        parser.add_argument(field, type=Path)
    args = parser.parse_args()
    sha256 = hashlib.sha256(args.exe.read_bytes()).hexdigest()
    print(json.dumps({"exe":sha256, "normal":panel(args.normal, sha256, False, 120),
                      "rapid":panel(args.rapid, sha256, True, 150),
                      "resident":resident(args.residency, 7200, sha256)}, indent=2))
