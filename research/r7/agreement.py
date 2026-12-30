"""Compare independent first-pass categorical annotations, including unknowns."""
import argparse
import csv
from collections import Counter, defaultdict
from decimal import Decimal
import json
from pathlib import Path

from event_qc import require, token, POINTS

LABELS={"target_speech":("present","absent","unknown"),
        "picture_match":("match","mismatch","unknown")}


def summarize(path):
    grouped=defaultdict(lambda:defaultdict(dict))
    with path.open(encoding="utf-8-sig", newline="") as stream:
        for r in csv.DictReader(stream,delimiter="\t"):
            require(r["first_pass"] in {"0","1"},"first_pass must be 0 or 1")
            if r["first_pass"]=="0" or r["metric"]=="arrival_s":
                continue
            metric=r["metric"]
            require(metric in LABELS and r["label"] in LABELS[metric],"unexpected label")
            require(r["point_id"] in POINTS and token(r["annotator"]) and token(r["trial_id"])
                    and token(r["evidence_ref"]), "missing reference")
            a,b=map(Decimal,(r["content_start_s"],r["content_end_s"]))
            require(a.is_finite() and b.is_finite() and 0<=a<b,"bad window")
            key=(r["trial_id"],a,b)
            labels=grouped[metric,r["point_id"]][key]
            require(r["annotator"] not in labels and len(labels)<2,"expected two distinct primary annotators")
            labels[r["annotator"]]=r["label"]
    require(grouped,"no first-pass categorical labels")
    report=[]
    for (metric,point),group in sorted(grouped.items()):
        matrices=defaultdict(Counter)
        unpaired=[]
        for (tid,a,b),labels in group.items():
            if len(labels)!=2:
                unpaired.append([tid,str(a),str(b)])
                continue
            raters=tuple(sorted(labels))
            matrices[raters][tuple(labels[r] for r in raters)]+=1
        stats=[]
        for raters,c in sorted(matrices.items()):
            n=sum(c.values())
            cols=LABELS[metric]
            equal=sum(c[x,x] for x in cols)
            chance=sum(sum(c[x,y] for y in cols)*sum(c[y,x] for y in cols) for x in cols)
            stats.append(dict(annotators=raters,labels=cols,matrix=[[c[x,y] for y in cols] for x in cols],
                              paired=n,agreement=equal/n,kappa=(equal*n-chance)/(n*n-chance) if chance!=n*n else None))
        report.append(dict(metric=metric,point=point,observed_windows=len(group),
                           events=len({k[0] for k in group}),unpaired=unpaired,results=stats))
    return report


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("table",type=Path)
    print(json.dumps(summarize(p.parse_args().table),indent=2))
