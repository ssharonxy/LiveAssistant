"""Freeze before inference. This entry point has no truth argument or truth reader."""
import argparse
from contextlib import closing
from hashlib import sha256
from itertools import product
import json
import os
from pathlib import Path
import sqlite3

from assessment import assess, load, planner_from_env
from prepare import check, digest, write
from rules import ABLATIONS, METHODS

MASKS={"all":[],"no_P1":["P1"],"no_P2":["P2"],"no_P3":["P3"],
       "no_aux":["A1","A2","A3","V1","V2","N1","D1"],"no_A2":["A2"],"no_V2":["V2"]}
FILES=["rules.py","assessment.py","benchmark.py","features.py","study.py","assemble.py","evaluate.py","evidence.py","prepare.py","protocol.py"]


def versions():
    return {name:digest(Path(__file__).with_name(name)) for name in FILES}


def index_hash(con, tid):
    h=sha256()
    for row in con.execute("""SELECT e.id,e.t,e.point,e.metric,e.body,c.t FROM evidence e
        LEFT JOIN content_times c ON e.tid=c.tid AND e.id=c.id WHERE e.tid=? ORDER BY e.id""",(tid,)):
        h.update(json.dumps(list(row),separators=(",",":")).encode())
    return h.hexdigest()


def snapshot(con, schedule, split, methods, masks, ablations, budget):
    check(all(x and len(set(x))==len(x) for x in (methods,masks,ablations)),"missing or duplicate options")
    check(set(methods)<=set(METHODS) and set(masks)<=MASKS.keys() and
          set(ablations)<=set(ABLATIONS) and 0<=budget<=8,"invalid protocol")
    groups, selected, trial_ids, frozen = {},[],set(),{}
    for r in schedule:
        check(set(r)=={"trial_id","session_id","split","scene","material_id"},"non-neutral schedule")
        tid=r["trial_id"]
        check(tid not in trial_ids,"duplicate trial")
        trial_ids.add(tid)
        for key in ("session_id","material_id"):
            group=groups.setdefault((key,r[key]),r["split"])
            check(group==r["split"],"session or material leakage")
        if r["split"]!=split:
            continue
        trial=con.execute("SELECT * FROM trials WHERE trial_id=?",(tid,)).fetchone()
        if not trial:
            selected.append(dict(**r,missing=True))
            continue
        info=load(con,trial)
        check(info and trial["session_id"]==r["session_id"] and
              all(info[k]==r[k] for k in ("material_id","split","scene")), "foreign trial")
        check(info["duration_s"]<=600,"select one protocol event per trial")
        cfg=[info["threshold_rev"],info["limits"]]
        check(frozen.setdefault("limits",cfg)==cfg,"thresholds not frozen")
        selected.append(dict(**r,mode=trial["mode"],sha256=trial["sha256"],
                  index_sha=index_hash(con,tid),study_sha=sha256(json.dumps(info,sort_keys=True).encode()).hexdigest(),
                  duration_s=info["duration_s"],graph_rev=info["graph_rev"],alignment_rev=info["alignment_rev"]))
    check(selected,"empty split")
    return dict(split=split,trials=selected,settings=frozen,methods=methods,masks=masks,ablations=ablations,
                budget=budget,code=versions(),model=os.environ.get("LIVEASSISTANT_LOCAL_MODEL"))


def connect(path):
    con=sqlite3.connect(path.resolve().as_uri()+"?mode=ro",uri=True)
    con.row_factory=sqlite3.Row
    return con


def freeze(db, schedule, output, split="blind", methods=METHODS, masks=("all",), ablations=("none",),budget=3):
    check(not output.exists() and split in ("development","blind","pilot"),"invalid freeze request")
    with closing(connect(db)) as con:
        spec=snapshot(con,json.loads(schedule.read_bytes()),split,list(methods),list(masks),list(ablations),budget)
    write(output,spec)
    return digest(output)


def run(db,protocol,output):
    spec=json.loads(protocol.read_bytes())
    check(not output.exists() and spec["code"]==versions() and
          spec["model"]==os.environ.get("LIVEASSISTANT_LOCAL_MODEL"),"protocol or software changed")
    planner=planner_from_env()
    output.mkdir(parents=True)
    write(output/"protocol.json",spec)
    with closing(connect(db)) as con,(output/"runs.jsonl.partial").open("x") as f:
        con.execute("BEGIN")
        for row in spec["trials"]:
            if row.get("missing"):
                continue
            tid=row["trial_id"]
            trial=con.execute("SELECT * FROM trials WHERE trial_id=?",(tid,)).fetchone()
            check(trial and trial["sha256"]==row["sha256"] and trial["mode"]==row["mode"],"index changed")
            info=load(con,trial)
            check(index_hash(con,tid)==row["index_sha"],"indexed evidence changed")
            check(sha256(json.dumps(info,sort_keys=True).encode()).hexdigest()==row["study_sha"],"context changed")
            for method,mask,abl,kind in product(spec["methods"],spec["masks"],spec["ablations"],("E1","E2","E3")):
                if abl!="none" and method not in ("adaptive","agent"):
                    continue
                options=dict(start_s=0,end_s=row["duration_s"],kind=kind,budget=spec["budget"],
                             method=method,hide=",".join(MASKS[mask]),ablation=abl)
                try:
                    report=assess(con,dict(trial),options,planner)
                except (ValueError,TimeoutError,PermissionError) as e:
                    report=dict(status="failed",reason=type(e).__name__)
                f.write(json.dumps(dict(trial_id=tid,mask=mask,method=method,ablation=abl,kind=kind,
                     report=report),separators=(",",":"),allow_nan=False)+"\n")
    (output/"runs.jsonl.partial").rename(output/"runs.jsonl")
    write(output/"checksums.json",{n:digest(output/n) for n in ("runs.jsonl","protocol.json")})


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    subs=p.add_subparsers(dest="cmd",required=True)
    f=subs.add_parser("freeze")
    f.add_argument("db",type=Path)
    f.add_argument("schedule",type=Path)
    f.add_argument("output",type=Path)
    f.add_argument("--split",default="blind")
    f.add_argument("--methods",nargs="+",default=METHODS)
    f.add_argument("--masks",nargs="+",default=["all"])
    f.add_argument("--ablations",nargs="+",default=["none"])
    f.add_argument("--budget",type=int,default=3)
    r=subs.add_parser("run")
    for name in ("db","protocol","output"):
        r.add_argument(name,type=Path)
    args=vars(p.parse_args())
    fn=freeze if args.pop("cmd")=="freeze" else run
    print(fn(**args) or "finished")
