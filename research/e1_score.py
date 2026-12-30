"""Independent E1 scorer. Never imported by inference. One row per original trial per arm."""
from collections import Counter, defaultdict
from statistics import mean
import json

from prepare import check, digest, write

# Verify the private annotation independently of the inference signatures.
BOUNDARY = {"A01":None, "A02":["A1","A2"], "A03":["A2","A3"], "A04":["A3","P1"], "A05":["P1","P2"]}


def cohort(planned, labels):
    selected = {}
    check(set(labels)==set(planned), "missing MOCK labels")
    for tid,label in labels.items():
        check(label["mode"]==planned[tid]["mode"]=="MOCK" and label["verified"] is True
              and label["reviewer"] and label["session_id"]==planned[tid]["session_id"], "invalid MOCK review")
        if label["group"]!="E1":
            continue
        cause=label.get("root_cause")
        check(cause in BOUNDARY and label["bounds"]==BOUNDARY[cause] and label["outcome"]=="triggered"
              and label["interval_s"]==[30,40], "missing or inconsistent independent E1 cause")
        if cause!="A05":
            selected[tid]=cause
    check(selected,"no controlled E1 trials")
    return selected


def event_row(report, cause, session):
    roots=report["causes"]
    scores=report["scores"]
    one=len(roots)==1 and not report["abstention"]
    check(len(set(roots))==len(roots) and set(roots)<=set(BOUNDARY)-{"A05"}, "invalid prediction")
    trace=report["query_log"]
    check(len(trace)==report["query_count"]==len({q["point"] for q in trace})<=report["budget"]
          and all(q["cost"]==1 and q["point"] in ("A1","A2","A3") for q in trace),"invalid cost")
    return dict(trial_id=report["trial_id"],session=session,variant=report["variant"],method=report["method"],
                truth=cause,causes=" ".join(roots),size=len(roots),miss=cause not in roots,
                correct=one and cause in roots, wrong=one and cause not in roots,
                abstention=report["abstention"],fallback=report.get("fallback"),
                executed=report.get("model_executed",True),
                top=max(scores,key=scores.get) if scores and report["abstention"] in (None,"below_threshold") else None,
                confidence=max(scores.values(),default=0),cost=len(trace),order=" ".join(q["point"] for q in trace),
                elapsed_ms=report["elapsed_ms"],refs=" ".join(report["refs"]))


def ranked(rows):
    return sorted((r for r in rows if r["top"]),key=lambda r:(-r["confidence"],r["trial_id"]))


def risk(rows, target):
    chosen=ranked(rows)[:target]
    wrong=sum(r["top"]!=r["truth"] for r in chosen)
    return len(chosen),wrong,wrong/len(chosen) if chosen else None


def select_pair(groups, sessions):
    # No fitting is performed. Each development session is held out once for scoring.
    folds={}
    for (variant,method),rows in groups.items():
        if variant!="clean" or not method.startswith("e1_pair_"):
            continue
        folds[method]=[]
        for session in sessions:
            held=[r for r in rows if r["session"]==session]
            count,wrong,_=risk(held,len(held)//2)
            check(count and count==len(held)//2,"development fold cannot attain coverage")
            folds[method].append(dict(session=session,count=count,wrong=wrong))
    return min(folds,key=lambda m:(sum(x["wrong"] for x in folds[m]),m)),folds


def grade(results,truth,dest,spec,planned,labels,export):
    causes=cohort(planned,labels)
    expected={(tid,v,m) for tid in planned for v in spec["variants"] for m in spec["methods"]}
    groups=defaultdict(list)
    rows=[]
    with (results/"runs.jsonl").open() as source:
        for item in map(json.loads,source):
            tid,v,m=item["trial_id"],item["variant"],item["method"]
            key=(tid,v,m)
            check(key in expected,"duplicate or foreign prediction")
            expected.remove(key)
            report=item["report"]
            check(report["trial_id"]==tid and report["sha256"]==planned[tid]["sha256"]
                  and report["context_sha256"]==planned[tid]["study_sha"]
                  and report["window_s"]==spec["window_s"] and report["method"]==m and report["variant"]==v
                  and report["kind"]=="E1" and report["mode"]=="MOCK", "prediction identity mismatch")
            if tid in causes:
                row=event_row(report,causes[tid],planned[tid]["session_id"])
                rows.append(row)
                groups[v,m].append(row)
    check(not expected,"incomplete prediction matrix")
    sessions=sorted({r["session"] for r in rows})
    fixed=spec.get("fixed")
    dest.mkdir(parents=True)
    if spec["split"]=="development":
        fixed,folds=select_pair(groups,sessions)
        write(dest/"selection.json",dict(split="development",method=fixed,folds=folds,
              sessions=sessions,code=spec["code"],prediction_sha256=digest(results/"runs.jsonl")))
    totals=[]
    target=len(causes)//2
    for variant in spec["variants"]:
        comparison=[fixed,"e1_branch","e1_gain","e1_plan"] if fixed else []
        common=min([target]+[len(ranked(groups[variant,m])) for m in comparison])
        for method in spec["methods"]:
            group=groups[variant,method]
            fallback=sum(bool(r["fallback"]) for r in group)
            valid=[r for r in group if not r["fallback"] and r["executed"]]
            n=len(valid)
            correct=sum(r["correct"] for r in valid)
            wrong=sum(r["wrong"] for r in valid)
            single=correct+wrong
            count,bad,rate=risk(valid,target) if method in comparison else (None,None,None)
            matched=risk(valid,common) if method in comparison else (None,None,None)
            totals.append(dict(variant=variant,method=method,n=n,fallback=fallback,not_run=len(group)-n-fallback,correct=correct,
                wrong=wrong,undecided=n-single,coverage=single/n if n else None,risk=wrong/single if single else None,
                missed=sum(r["miss"] for r in valid) if n else None,
                mean_size=mean(r["size"] for r in valid) if n else None,
                mean_cost=mean(r["cost"] for r in valid) if n else None,
                target_count=target if method in comparison else None,selected=count,
                selected_coverage=count/n if n and count is not None else None,selected_wrong=bad,selected_risk=rate,
                common_count=matched[0],common_wrong=matched[1],common_risk=matched[2]))
    export(dest/"events.csv",rows)
    export(dest/"metrics.csv",totals)
    baseline={(r["trial_id"],r["variant"]):r for r in rows if r["method"]=="e1_strict"}
    changes=[]
    for row in rows:
        ref=baseline[row["trial_id"],row["variant"]]
        if row["method"]=="e1_strict":
            continue
        if row["method"] in ("e1_bayes","e1_pyrca"):
            check(row["refs"]==ref["refs"] and row["order"]==ref["order"],"unpaired evidence")
        if (row["causes"],row["abstention"])!=(ref["causes"],ref["abstention"]) or row["fallback"]:
            changes.append(dict(**row,strict_causes=ref["causes"],strict_abstention=ref["abstention"]))
    export(dest/"differences.csv",changes)
    inventory=dict(split=spec["split"],mode="MOCK",original_events=len(causes),sessions=sessions,
                   distribution=dict(Counter(causes.values())),fixed=fixed,truth_sha256=digest(truth),
                   prediction_sha256=digest(results/"runs.jsonl"))
    write(dest/"inventory.json",inventory)
    return inventory
