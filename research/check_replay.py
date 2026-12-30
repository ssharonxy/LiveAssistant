"""Check the 72-trial MOCK replay, including optional browser JSON exports.
Reads only public evidence and predictions. Never reads the independent labels.
"""
import argparse
from contextlib import closing
import json
from math import isclose
from pathlib import Path
from urllib.parse import urlencode

import benchmark
import evidence
from prepare import check

CASES = (
    ("T1031","E1",30,40,"",["A1","A2"]),
    ("T1031","E1",30,40,"A2",["A1","A3"]),
    ("T1023","E2",30,40,"",["V2","P2"]),
    ("T1022","E3",0,75,"",["P1","P2"]),
    ("T1022","E3",0,75,"P2",["P1","P3"]),
    ("T1021","E1",0,75,"",None),
    ("T1030","E3",0,75,"",None),
)


def stable(report):
    result=json.loads(json.dumps(report,allow_nan=False))  # Match HTTP tuple-to-array conversion.
    result.pop("elapsed_ms",None)
    for query in result.get("query_log",[]):
        query.pop("elapsed_ms",None)
    return result


def equivalent(left, right):
    """Only successful PyRCA scores can vary with floating-point reduction order."""
    a, b = stable(left), stable(right)
    if all(r.get("actual_method") == "e1_pyrca" and r.get("model_executed") is True
           and not r.get("fallback") for r in (a, b)):
        x, y = a.pop("scores", None), b.pop("scores", None)
        if not all(isinstance(scores, dict) and scores.keys() == set(benchmark.e1.ROOTS)
                   and all(type(v) in (int, float) and 0 <= v <= 1 for v in scores.values())
                   for scores in (x, y)):
            return False
        if not all(isclose(x[k], y[k], rel_tol=0, abs_tol=1e-12) for k in x):
            return False
    return a == b


def query(con,tid,kind,a,b,hide="",method="adaptive",budget=None):
    args=dict(kind=kind,start_s=a,end_s=b,hide=hide,method=method)
    if budget is not None:
        args["budget"]=budget
    code,data=evidence.query(con,f"/api/v1/trials/{tid}/assessment?"+urlencode(args))
    check(code==200 and data["mode"]=="MOCK" and data["trial_id"]==tid,"expected MOCK response")
    return data


def check_export(con,job):
    report=job["report"]
    check(job["status"]=="completed" and job["trial_id"]==report["trial_id"],"invalid job")
    check(report["method"] not in ("agent","B3"),"only deterministic runs can be compared")
    actual=query(con,job["trial_id"],report["kind"],*report["window_s"],",".join(report["masked"]),
                 report["method"],report["budget"])
    check(equivalent(report,actual),"export differs from the local replay")


def run(root,exports):
    with closing(benchmark.connect(root/"mock.db")) as con:
        con.execute("BEGIN")
        for tid,kind,a,b,mask,bounds in CASES:
            report=query(con,tid,kind,a,b,mask)
            check(report["bounds"]==bounds and report["detected"]==bool(bounds),f"{tid} unexpected diagnosis")
            if kind=="E3":
                check(set(report["delays"])=={"d12","d23","d13"},"missing delay curve")
                if mask:
                    check(not report["delays"]["d12"]["samples"] and not report["delays"]["d23"]["samples"],
                          "masked segment used")
            print(tid,kind,mask or "all",report["status"],report["bounds"])
        count=0
        for split in ("development","blind"):
            with (root/split/"runs.jsonl").open() as f:
                for item in map(json.loads,f):
                    if item["variant"]!="clean":
                        continue
                    r=item["report"]
                    result=query(con,item["trial_id"],"E1",*r["window_s"],method=item["method"])
                    check(equivalent(result,r),f"API mismatch on {item['trial_id']} / {item['method']}")
                    count+=1
        check(count==72*len(benchmark.e1.METHODS),"incomplete MOCK matrix")
        for file in exports:
            check_export(con,json.loads(file.read_bytes()))
        print(f"{count} API comparisons and {len(exports)} browser exports verified")


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root",type=Path)
    parser.add_argument("exports",type=Path,nargs="*")
    run(**vars(parser.parse_args()))
