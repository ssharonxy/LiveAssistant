"""Independent scoring. The truth file is never passed to the diagnosis process."""
import argparse
from collections import Counter, defaultdict
import csv
from html import escape
import json
from pathlib import Path
from statistics import mean

from prepare import check, digest, write
from protocol import separate
from study import AUDIO, VIDEO, MAIN, finite


def ratio(x, y):
    return x/y if y else None


def iou(a,b):
    if not a or not b:
        return 0.
    return max(0,min(a[1],b[1])-max(a[0],b[0]))/max(.000001,max(a[1],b[1])-min(a[0],b[0]))


def alignment_errors(label,report):
    """Compare only to independent withheld delay checks at the same content time."""
    errors=[]
    for mark in label.get("delay_checks",[]):
        t=mark["content_s"]
        curve=report.get("delays",{}).get(mark["pair"],{})
        samples=curve.get("samples",[])
        if samples:
            x,y=min(samples,key=lambda pair:abs(pair[0]-t))
            if abs(x-t)<=.05:
                errors.append(abs(y-mark["delay_s"]))
    return errors


def score(label,r,kind):
    errors=alignment_errors(label,r)
    positive=label["outcome"]=="triggered"
    expected=label.get("bounds")
    actual=r["bounds"]
    path={"E1":AUDIO,"E2":VIDEO,"E3":MAIN}[kind]
    identifiable=label.get("identifiable",False)
    exact=False
    contains=False if expected else None
    length=None
    if actual:
        i,j=map(path.index,actual)
        length=j-i
        exact=length==1
        if expected:
            a,b=map(path.index,expected)
            contains=i<=a<b<=j
    trend=r.get("delays",{}).get("d13",{})
    slope=(trend.get("trend") or {}).get("slope")
    growth=(trend.get("trend") or {}).get("growth_s")
    return dict(positive=positive,hit=r["detected"] is True,abstained=r["detected"] is None,
         status=r["status"],iou=iou(label.get("interval_s"),r["interval_s"]) if positive else None,
         has_bounds=bool(actual),exact=exact,correct_exact=actual==expected if positive and identifiable else None,
         wrong_exact=exact and (not identifiable or actual!=expected),contains=contains if positive else None,
         length=length,candidates=len(r["candidates"]),appropriate_refusal=not exact if positive and not identifiable else None,
         coverage=trend.get("coverage",r.get("coverage")),uncertainty_s=trend.get("error_s"),
         alignment_mae_s=mean(errors) if errors else None,alignment_checks=len(errors),
         slope_error=abs(slope-label["slope"]) if slope is not None and label.get("slope") is not None else None,
         growth_error_s=abs(growth-label["growth_s"]) if growth is not None and label.get("growth_s") is not None else None,
         queries=r["query_count"],query_ms=sum(q["elapsed_ms"] for q in r["query_log"]),elapsed_ms=r["elapsed_ms"])


def summary(rows):
    tp=sum(r["positive"] and r["hit"] for r in rows)
    fn=sum(r["positive"] and not r["hit"] for r in rows)
    fp=sum(not r["positive"] and r["hit"] for r in rows)
    negative=sum(not r["positive"] for r in rows)
    out=dict(n=len(rows),tp=tp,fp=fp,fn=fn,precision=ratio(tp,tp+fp),recall=ratio(tp,tp+fn),
        accuracy=ratio(sum(not r["abstained"] and r["hit"]==r["positive"] for r in rows),len(rows)),
        f1=ratio(2*tp,2*tp+fp+fn),false_alarm=ratio(fp,negative),
        decision_coverage=ratio(sum(not r["abstained"] for r in rows),len(rows)),
        localization_coverage=ratio(sum(r["positive"] and r["has_bounds"] for r in rows),tp+fn),
        false_exact=ratio(sum(r["wrong_exact"] for r in rows),sum(r["exact"] for r in rows)))
    for key in ("correct_exact","contains","iou","length","candidates","appropriate_refusal",
                "coverage","uncertainty_s","alignment_mae_s","slope_error","growth_error_s","queries","query_ms","elapsed_ms"):
        vals=[r[key] for r in rows if r[key] is not None]
        out[key]=mean(vals) if vals else None
    out["alignment_checks"]=sum(r["alignment_checks"] for r in rows)
    return out


def export(path,rows):
    with path.open("w",encoding="utf-8-sig",newline="") as f:
        if rows:
            out=csv.DictWriter(f,fieldnames=list(rows[0]))
            out.writeheader()
            out.writerows(rows)


def evaluate(results,truth,dest):
    separate(results,truth.parent)
    check(not dest.exists(),"use new report directory")
    sums=json.loads((results/"checksums.json").read_bytes())
    for name in ("runs.jsonl","protocol.json"):
        check(digest(results/name)==sums[name],"changed predictions")
    spec=json.loads((results/"protocol.json").read_bytes())
    planned={r["trial_id"]:r for r in spec["trials"]}
    labels={}
    for l in map(json.loads,truth.read_text().splitlines()):
        tid=l["trial_id"]
        if tid not in planned:
            continue
        check(tid not in labels and l["session_id"]==planned[tid]["session_id"],"duplicate/foreign truth")
        labels[tid]=l
    if spec.get("controlled"):
        from e1_score import grade
        return grade(results,truth,dest,spec,planned,labels,export)
    excluded=[]
    for tid,row in planned.items():
        l=labels.get(tid)
        reason=None
        if row.get("missing"):
            reason="not_collected"
        elif not l or l.get("verified") is not True or not l.get("reviewer"):
            reason="unverified"
        elif l.get("outcome") not in ("triggered","normal"):
            reason="failed_or_other_symptom"
        else:
            check(row["mode"]==l["mode"],"truth origin mismatch")
            if l["mode"]=="REPLAY":
                check(l.get("operator") and l["operator"]!=l["reviewer"] and l.get("recovery_verified") is True,
                      "independent recovery review required")
            if l["outcome"]=="triggered":
                a,b=l["interval_s"]
                check(l["group"] in ("E1","E2","E3") and finite(a) and a<b<=row["duration_s"],
                      "invalid effect interval")
                check(not l.get("identifiable") or l.get("bounds"),"missing cause boundary")
                if l.get("bounds"):
                    path={"E1":AUDIO,"E2":VIDEO,"E3":MAIN}[l["group"]]
                    lo,hi=map(path.index,l["bounds"])
                    check(lo<hi and (not l.get("identifiable") or hi==lo+1),"invalid cause interval")
            else:
                check(l["group"]=="control" and not l.get("bounds"),"invalid control")
        if reason:
            excluded.append(dict(trial_id=tid,reason=reason))
    skipped={r["trial_id"] for r in excluded}
    groups,rows,unscored=defaultdict(list),[],Counter()
    seen=set()
    with (results/"runs.jsonl").open() as f:
        for event in map(json.loads,f):
            tid,kind=event["trial_id"],event["kind"]
            key=(tid,kind,event["method"],event["mask"],event["ablation"])
            check(key not in seen and tid in planned, "duplicate or unexpected prediction")
            seen.add(key)
            if tid in skipped:
                continue
            l=labels[tid]
            if l["group"] not in (kind,"control"):
                continue
            report=event["report"]
            method=event["method"]
            if report.get("fallback") or report["status"]=="failed":
                unscored[(method,report.get("fallback","failed"))]+=1
                continue
            check(report["trial_id"]==tid and report["sha256"]==planned[tid]["sha256"],"prediction identity mismatch")
            if method in spec.get("protocols",{}):
                fixed=spec["protocols"][method]
                check(report["kind"]==kind==fixed["kind"] and report["method"]==method and
                      report["budget"]==fixed["budget"] and report["query_count"]<=report["budget"] and
                      report["context_sha256"]==planned[tid]["study_sha"], "invalid pilot report")
            sess=planned[tid]["session_id"]
            rec=dict(trial_id=tid,session=sess,kind=kind,method=method,mask=event["mask"],
                     ablation=event["ablation"],**score(l,report,kind))
            rows.append(rec)
            for session in (sess,"all"):
                groups[(kind,method,event["mask"],event["ablation"],session)].append(rec)
    totals=[dict(kind=k,method=m,mask=h,ablation=a,session=s,**summary(rs))
            for (k,m,h,a,s),rs in sorted(groups.items())]
    expected={(r["trial_id"],k,m,h,a) for r in planned.values() if not r.get("missing")
              for k in ("E1","E2","E3") for m in spec["methods"] for h in spec["masks"]
              if spec.get("protocols",{}).get(m,{}).get("kind",k)==k
              for a in spec["ablations"] if a=="none" or m in ("agent","adaptive")}
    check(seen==expected,"incomplete prediction matrix")
    dest.mkdir(parents=True)
    export(dest/"metrics.csv",totals)
    export(dest/"events.csv",rows)
    export(dest/"errors.csv",[r for r in rows if r["hit"]!=r["positive"] or r["wrong_exact"] or r["abstained"]])
    modes=sorted({r["mode"] for r in planned.values() if "mode" in r})
    check(len(modes)<=1,"mixed origins")
    tag="模拟数据 MOCK，仅用于软件验证" if modes==["MOCK"] else "已复核归档 REPLAY" if modes else "无已采样数据"
    selected=[r for r in totals if r["mask"]=="all" and r["ablation"]=="none" and r["session"]=="all"]
    counts=dict(planned=len(planned),reviewed=len(planned)-len(skipped),excluded=excluded,
                sessions=len({r["session_id"] for r in planned.values()}),mode=modes,split=spec["split"],
                unscored_runs=[dict(method=m,reason=r,n=n) for (m,r),n in sorted(unscored.items())],
                distribution=dict(Counter(l["group"] for tid,l in labels.items() if tid not in skipped)),
                prediction_sha256=sums["runs.jsonl"],truth_sha256=digest(truth))
    write(dest/"inventory.json",counts)
    plot=['<svg xmlns="http://www.w3.org/2000/svg" width="820" height="%d">'%(100+len(selected)*30),
          '<rect width="100%" height="100%" fill="white"/>',
          '<text x="24" y="28" font-size="18">'+escape(tag)+'</text>',
          '<text x="24" y="58">事件检测 F1　灰色为空值　full 为全量参考</text>']
    for i,r in enumerate(selected):
        y=88+i*30
        x=r["f1"]
        plot.append(f'<text x="24" y="{y}">{escape(r["kind"]+" / "+r["method"])}</text>')
        plot.append(f'<rect x="218" y="{y-14}" height="16" width="{(x or 0)*500:.2f}" fill="#17669a"/>')
        plot.append(f'<text x="736" y="{y}">{x:.3f}</text>' if x is not None else f'<text x="736" y="{y}" fill="gray">—</text>')
    (dest/"comparison.svg").write_text("\n".join(plot+["</svg>"]))
    lines=["# 跨观测点直播异常定位实验记录","",tag,"",
           f"本次为 {spec['split']} 分组，共 {counts['sessions']} 场，计划 {len(planned)} 轮，纳入 {counts['reviewed']} 轮。",
           "同一轮的遮蔽和消融只用于配对比较。对照轮按异常类型分别计分。各场次共享节目内容，不能按帧计算独立样本数。",
           "","|实验|方法|轮次|召回率|F1|定位覆盖|错误精确归因率|平均补查|","|---|---|---:|---:|---:|---:|---:|---:|"]
    for r in selected:
        values=["—" if r[k] is None else f"{r[k]:.3f}" for k in ("recall","f1","localization_coverage","false_exact","queries")]
        lines.append(f'|{r["kind"]}|{r["method"]}|{r["n"]}|'+"|".join(values)+"|")
    lines+=["","缺测、未触发、未复核与模型回退详见 inventory.json。无可用分母时保留空值。阳性拒判计入漏检，另列判定覆盖。","",
            "仅对已冻结的真实样本进行研究解释。模拟结果不能用于证明现场效果或方法优越性。"]
    data=["# LiveAssist-RCA v1 候选数据说明","",tag,"",f"分组 {spec['split']}，已复核 {counts['reviewed']} 轮。",
          "","每轮为独立试验记录。场次内使用相同节目素材。控制、遮蔽和消融不增加独立场次数。",
          "证据版本、阈值和授权以封存协议与各轮归档为准。发布前须复查素材、人物、设备标识及独立复核权限。",
          "","|场次|试验|场景|素材|图版本|对齐版本|纳入状态|","|---|---|---|---|---|---|---|"]
    reasons={x["trial_id"]:x["reason"] for x in excluded}
    for tid,row in planned.items():
        values=[row.get(k,"—") for k in ("session_id","trial_id","scene","material_id","graph_rev","alignment_rev")]
        data.append("|"+"|".join(values+[reasons.get(tid,"已复核")])+"|")
    (dest/"dataset.md").write_text("\n".join(data)+"\n")
    (dest/"report.md").write_text("\n".join(lines)+"\n")
    return counts


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    for key in ("results","truth","dest"):
        p.add_argument(key,type=Path)
    print(evaluate(**vars(p.parse_args())))
