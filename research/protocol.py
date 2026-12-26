"""Operator-only planning, quality gates and append-only truth records."""
import argparse
import json
import os
from pathlib import Path
import random
import re
import secrets
import shutil
import statistics
from datetime import datetime, timezone

from prepare import check, write

CONDITIONS = dict(zip("A01 A02 A03 A04 A05 V01 V02 V03 L01 L02".split(),
                      "F01 F02 F03 F06 F09 F06 F08 F09 F09 F10".split()))
SCENES = ("speech", "slides", "dialogue")
POINTS = "A1 A2 A3 V0 V1 V2 P1 P2 P3 D1 N1".split()


def separate(public, private):
    a, b = public.resolve(), private.resolve()
    check(not a.is_relative_to(b) and not b.is_relative_to(a), "private root must be separate")


def plan(public, private, seed=None, exclude=()):
    separate(public, private)
    check(not public.exists() and not private.exists(), "use new study directories")
    check(set(exclude) <= CONDITIONS.keys(), "unknown condition")
    seed = secrets.randbits(64) if seed is None else seed
    rng = random.Random(seed)
    active = [c for c in CONDITIONS if c not in exclude]
    check(active, "no eligible conditions")
    private.mkdir(mode=0o700, parents=True)
    public.mkdir(mode=0o700, parents=True)
    ops, trials = [], []
    for n in range(8):
        split = "pilot" if n < 2 else ("development" if n < 5 else "blind")
        order = active.copy() if n < 2 else active + ["N01", "N02"]
        rng.shuffle(order)
        for code in order:
            row = dict(session_id=f"S{n+1:03}", trial_id=f"T{1001+len(trials)}",
                       scene=SCENES[(n-2) % 3] if n >= 2 else "pilot", split=split,
                       material_id=f"M{n+1:03}")
            trials.append(row)
            ops.append(dict(**row, condition=code, location=CONDITIONS.get(code)))
    write(public / "schedule.json", trials)
    write(private / "operators.json", dict(seed=seed, excluded=list(exclude), trials=ops))
    write(public / "inventory.json", [dict(point_id=p, source_id="", host="", port="", cable="",
          boundary="", permission=False, verified=False, reason="unverified") for p in POINTS])
    return {"pilot": 2*len(active), "formal": 6*(len(active)+2)}


def mark(private, trial, operator, action, offset, note=""):
    check(re.fullmatch("T[0-9]+", trial) and re.fullmatch(r"[A-Za-z0-9_.-]+", operator), "invalid ID")
    check(action in ("attempt","effective","restored","failed","review") and 0 <= offset < 86400,
          "invalid action/time")
    check(any(t["trial_id"] == trial for t in json.loads((private/"operators.json").read_bytes())["trials"]),
          "trial outside protocol")
    record = dict(trial_id=trial, operator=operator, action=action, offset_s=offset,
                  utc=datetime.now(timezone.utc).isoformat(), note=note)
    with (private/"injection.jsonl").open("a", encoding="utf8") as f:
        f.write(json.dumps(record, ensure_ascii=False)+"\n")
        f.flush()
        os.fsync(f.fileno())


def verify(private, label):
    """Independent reviewer appends one adjudicated observation, including failures."""
    row=json.loads(label.read_bytes())
    plan=json.loads((private/"operators.json").read_bytes())["trials"]
    tid=row["trial_id"]
    op=next((r for r in plan if r["trial_id"]==tid),None)
    check(op and row["session_id"]==op["session_id"] and row["mode"]=="REPLAY","foreign label")
    group={"A":"E1","V":"E2","L":"E3","N":"control"}[op["condition"][0]]
    check(row["group"]==group and row["outcome"] in ("triggered","normal","failed","other","uncertain"),
          "review does not match protocol")
    check(row["operator"] and row["reviewer"] and row["operator"]!=row["reviewer"] and
          row.get("references") and row.get("confidence") in ("high","medium","low"),"review required")
    check(type(row.get("verified")) is bool and type(row.get("identifiable")) is bool,"invalid review")
    if row["outcome"] in ("triggered","normal"):
        check(row["verified"] and row.get("recovery_verified") is True and
              (group=="control")== (row["outcome"]=="normal"),"effect or recovery unverified")
        if group!="control":
            check((private/"injection.jsonl").is_file(),"missing operator log")
            entries=[r for r in map(json.loads,(private/"injection.jsonl").read_text().splitlines())
                     if r["trial_id"]==tid and r["operator"]==row["operator"]]
            actions=[r["action"] for r in entries if r["action"]!="review"]
            times=[r["offset_s"] for r in entries if r["action"]!="review"]
            check(actions==["attempt","effective","restored"] and times[0]<=times[1]<times[2],
                  "missing operation or recovery")
            a,b=row["interval_s"]
            check(0<=a<b and (not row["identifiable"] or row.get("bounds")), "invalid effect")
    out=private/"labels.jsonl"
    with out.open("a+",encoding="utf8") as f:
        f.seek(0)
        check(all(json.loads(l)["trial_id"]!=tid for l in f),"already reviewed")
        row["reviewed_at"]=datetime.now(timezone.utc).isoformat()
        f.write(json.dumps(row,allow_nan=False)+"\n")
        f.flush()
        os.fsync(f.fileno())
    return {"trial_id":tid,"recorded":True}


def pilot_report(private):
    """Operator only. Keep failures visible and never alter an existing assignment."""
    trials=json.loads((private/"operators.json").read_bytes())["trials"]
    records=private/"labels.jsonl"
    rows=[json.loads(line) for line in records.read_text().splitlines()] if records.exists() else []
    labels={r["trial_id"]:r for r in rows}
    check(len(labels)==len(rows),"duplicate review")
    output={}
    for op in trials:
        if op["split"]!="pilot":
            continue
        r=labels.get(op["trial_id"],{})
        stats=output.setdefault(op["condition"],dict(planned=0,verified=0,identifiable=0,outcomes=[]))
        stats["planned"]+=1
        stats["outcomes"].append(r.get("outcome","missing"))
        if r.get("verified") and r.get("recovery_verified") and r.get("outcome")=="triggered":
            stats["verified"]+=1
            stats["identifiable"]+=int(r["identifiable"])
    return output


def preflight(inventory, bundle=None, stage="baseline", sustained_Bps=None, media=(), interface_bps=None):
    rows = json.loads(inventory.read_bytes())
    points = {r["point_id"]: r for r in rows}
    check(len(rows) == len(points) and set(points) <= set(POINTS), "invalid inventory")
    gaps = [p for p in POINTS if not all(points.get(p, {}).get(k)
            for k in ("source_id","host","port","boundary","verified","permission"))]
    blockers = [p for p in ("P1","P2","P3") if p in gaps]
    for p,b in (("P1","pgm"),("P3","playback")):
        if p not in gaps and points[p]["boundary"]!=b:
            blockers.append(p+"_boundary")
    if not blockers and points["P3"]["host"] in (points["P1"]["host"],points["P2"]["host"]):
        blockers.append("P3_not_independent")
    if not blockers and points["P2"]["boundary"] not in ("receiver","sender_copy"):
        blockers.append("P2_unverified")
    tools = {x: bool(shutil.which(x)) for x in ("ffmpeg","ffprobe")}
    blockers += [x for x in tools if not tools[x]]
    report = dict(stage=stage, tools=tools, missing=gaps, blockers=blockers,
                  disk_free_bytes=shutil.disk_usage(inventory.parent).free)
    minimum = {"baseline":300,"agent":900,"single":900,"double":900,"triple":900,"steady":1800}[stage]
    if not bundle:
        blockers.append("missing_resource_run")
    else:
        q = json.loads((bundle/"quality.json").read_bytes())
        duration = (datetime.fromisoformat(q["ended_at"])-datetime.fromisoformat(q["started_at"])).total_seconds()
        report.update(duration_s=duration, required_s=minimum)
        if q["final"]["mode"] != "LIVE" or duration < minimum:
            blockers.append("duration_or_mode")
        all_samples=[r for f in sorted(bundle.glob("samples-*.jsonl")) for r in
                     map(json.loads,f.read_text().splitlines())]
        samples=[r for r in all_samples if r["point_id"]=="HOST"]
        for name in ("tx_bps","rx_bps","outputSkippedFrames","outputCongestion","backlog_bytes","queue_drops"):
            seq=[r["values"][name] for r in all_samples if r.get("values",{} ) and name in r["values"]]
            if seq:
                report[name]=dict(mean=statistics.mean(seq),maximum=max(seq),delta=seq[-1]-seq[0])
                if name in ("tx_bps","rx_bps") and (not interface_bps or max(seq)>.8*interface_bps):
                    blockers.append(name)
                if name in ("outputSkippedFrames","queue_drops") and seq[-1]>seq[0]:
                    blockers.append(name)
        if not any(k in report for k in ("tx_bps","rx_bps")):
            blockers.append("interface_unmeasured")
        required={"single":["P1"],"double":["P1","P2"],"triple":["P1","P2","P3"],
                  "steady":["P1","P2","P3"]}.get(stage,[])
        report["tracks"]={}
        for directory in media:
            meta=json.loads((directory/"media.json").read_bytes())
            check(meta["mode"]=="LIVE" and meta["trial_id"]==q["final"]["trial_id"] and
                  meta["session_id"]==q["final"]["session_id"],"foreign load test")
            for track in meta["tracks"]:
                p=track["point_id"]
                parts=track.get("segments") or []
                duration=sum(s["end_s"]-s["start_s"] for s in parts)
                gaps=sum(b["start_s"]-a["end_s"]>.15 for a,b in zip(parts,parts[1:]))
                report["tracks"][p]=dict(duration_s=duration,gaps=gaps,errors=track.get("errors",[]))
                if track["status"]!="valid" or duration<minimum or gaps:
                    blockers.append("capture_"+p)
        blockers.extend("missing_"+p for p in required if p not in report["tracks"])
        if len(samples) < minimum / 5 * .95:
            blockers.append("low_coverage")
        for name in ("cpu_busy_pct","memory_pressure","swap_used_bytes","disk_write_Bps"):
            seq = [r["values"][name] for r in samples if r.get("values") and name in r["values"]]
            if not seq or len(seq) < .95*len(samples):
                blockers.append(name+"_missing")
                continue
            report[name] = dict(mean=statistics.mean(seq), maximum=max(seq), delta=seq[-1]-seq[0])
            if ((name == "cpu_busy_pct" and statistics.mean(seq) > 70)
                    or (name == "swap_used_bytes" and seq[-1] > seq[0])
                    or (name == "memory_pressure" and max(seq) > 1)
                    or (name == "disk_write_Bps" and (not sustained_Bps or max(seq) > sustained_Bps*.8))):
                blockers.append(name)
        if any(r["missed_intervals"] or r["failed_samples"] for r in q["final"]["sources"]):
            blockers.append("capture_gaps")
    report["ready_for_review"] = not blockers
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="cmd", required=True)
    p = commands.add_parser("plan")
    p.add_argument("public", type=Path)
    p.add_argument("private", type=Path)
    p.add_argument("--seed", type=int)
    p.add_argument("--exclude", nargs="*", default=[])
    p = commands.add_parser("mark")
    p.add_argument("private", type=Path)
    for arg in ("trial","operator","action"):
        p.add_argument(arg)
    p.add_argument("offset", type=float)
    p.add_argument("--note", default="")
    p = commands.add_parser("pilot-report")
    p.add_argument("private",type=Path)
    p = commands.add_parser("verify")
    p.add_argument("private",type=Path)
    p.add_argument("label",type=Path)
    p = commands.add_parser("preflight")
    p.add_argument("--media",action="append",type=Path,default=[])
    p.add_argument("--interface-bps",type=float)
    p.add_argument("inventory", type=Path)
    p.add_argument("--bundle", type=Path)
    p.add_argument("--stage", choices=["baseline","agent","single","double","triple","steady"], default="baseline")
    p.add_argument("--sustained-Bps", type=float)
    args = vars(parser.parse_args())
    task = {"plan":plan, "mark":mark, "verify":verify, "pilot-report":pilot_report, "preflight":preflight}[args.pop("cmd")]
    print(json.dumps(task(**args), indent=2))
