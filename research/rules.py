"""Pure inference over authorized evidence. No database, file or device access."""
from collections import defaultdict
from statistics import median
from time import perf_counter

import e1
import pilot
from study import AUDIO, VIDEO, MAIN, VERSION

METHODS = ("B0","B1","B2","B3","B4","adaptive","agent","full")
ABLATIONS = ("none","no_alignment","no_route","no_aux","fixed","no_abstention")
METRICS = {"E1":"target_speech","E2":"picture_match","E3":"arrival_s"}


def locate(points, comparable):
    if not comparable:
        return "unaligned",None
    last = None
    for point,value in points:
        if value is True:
            last = point
        elif value is False:
            if last is None:
                return "missing_upstream",None
            return "interval",(last,point)
    return "no_transition",None


def runs(items, max_gap):
    groups=[]
    for t in sorted(set(items)):
        if not groups or t-groups[-1][-1]>max_gap:
            groups.append([])
        groups[-1].append(t)
    return groups


def slope(values):
    stride=max(1,len(values)//90)
    sample=values[::stride]
    return median((y2-y1)/(t2-t1) for i,(t1,y1) in enumerate(sample)
                  for t2,y2 in sample[i+1:] if t2>t1)


def growth(values, limits, uncertainty, segments=None):
    """Find sustained change and reject a single finite step between plateaus."""
    w=limits["window_s"]
    minimum=limits["growth_s"]+limits["baseline_noise_s"]+2*uncertainty
    best=None
    valid=[]
    for t in values:
        window=[(x,values[x]) for x in values if t<=x<=t+w]
        if segments and len({segments.get(x) for x,_ in window})>1:
            continue
        if len(window)<4 or window[-1][0]-t<w*.9:
            continue
        if any(b[0]-a[0]>limits["max_gap_s"] for a,b in zip(window,window[1:])):
            continue
        groups=[window[i*len(window)//4:(i+1)*len(window)//4] for i in range(4)]
        centers=[median(y for _,y in g) for g in groups]
        k=max(1,len(window)//10)
        delta=median(y for _,y in window[-k:])-median(y for _,y in window[:k])
        m=slope(window)
        rising=sum(b-a>limits["baseline_noise_s"]/3 for a,b in zip(centers,centers[1:]))
        jump=max(b[1]-a[1] for a,b in zip(window,window[1:]))
        triggered=delta>=minimum and m>=limits["slope"] and rising>=2 and jump<.75*delta
        item=dict(start_s=t,end_s=window[-1][0],growth_s=delta,slope=m,detected=triggered)
        if triggered:
            valid.append(item)
        if best is None or (triggered,delta)>(best["detected"],best["growth_s"]):
            best=item
    if best and valid:
        selected=[v for v in valid if not segments or segments.get(v["start_s"])==segments.get(best["start_s"])]
        best["interval_s"]=[selected[0]["start_s"],selected[-1]["end_s"]]
    return best


def delays(by_point,limits,start,end,segments=None):
    curves={}
    for key,left,right in (("d13","P1","P3"),("d12","P1","P2"),("d23","P2","P3")):
        a,b=by_point.get(left,{}),by_point.get(right,{})
        times=sorted(a.keys()&b.keys())
        paired={t:b[t][0]-a[t][0] for t in times}
        error=max((a[t][2]+b[t][2] for t in times),default=0)
        # Count covered time, not number of frames.
        covered=sum(min(end-t, min(1.,times[i+1]-t) if i+1<len(times) else 1.)
                    for i,t in enumerate(times))
        coverage=min(1.,covered/max(1,end-start))
        monotone=all(a[t][0]<a[u][0] and b[t][0]<b[u][0] for t,u in zip(times,times[1:]))
        reliable=monotone and all(d>=-error for d in paired.values())
        trend=growth(paired,limits,error,segments) if reliable and coverage>=limits["coverage"] else None
        curves[key]=dict(samples=[[t,y] for t,y in paired.items()],coverage=coverage,
                         error_s=error,trend=trend,comparable=reliable and bool(times))
    return curves


def diagnose(study, get, kind, start, end, method="adaptive", budget=3, hidden=(),
             ablation="none", planner=None, model=None):
    """get(point) is a restricted read capability. It is called only after budget checks."""
    begin=perf_counter()
    limits=study["limits"]
    segments={round(a["content_s"],6):a["segment"] for a in study["anchors"]}
    path=list(study["paths"].get(kind,MAIN))
    metric=METRICS[kind]
    trace, facts, refs, missing, conflicts=[],{},set(),set(),set()
    evidence, seen, observations={},set(),{}
    calls=0
    report=dict(rule=VERSION,kind=kind,method=method,actual_method=method,window_s=[start,end],
                budget=budget,ablation=ablation,basis=study["basis"],graph_rev=study["graph_rev"],
                alignment_rev=study["alignment_rev"],threshold_rev=study["threshold_rev"],
                query_log=trace, facts=facts, masked=sorted(hidden),bounds=None,detected=None,
                interval_s=None, candidates=[], alternatives=[], next_checks=[])
    controlled = method in e1.METHODS
    if controlled:
        report.update(method_version=e1.VERSION, model_config=e1.CONFIG, causes=[], scores={},
                      abstention=None, observations=observations)
    def finish(status):
        if controlled:
            report["unqueried"]=[p for p in e1.AUX if p not in seen and p not in hidden]
            if not report["causes"]:
                report["abstention"]=report["abstention"] or status
        if planner and method in ("agent","B3") and not report.get("fallback") and ablation!="fixed":
            # Model may defer or endorse the supported boundary, never invent a narrower one.
            option="/".join(report["bounds"]) if report["bounds"] else status
            options=[option,"abstain"]
            packet=dict(observations=observations,route=path,detected=report["detected"],status=status)
            if kind=="E3":
                packet["trends"]={k:v["trend"] for k,v in report.get("delays",{}).items()}
            answer=planner("select",kind,packet,options)
            if answer not in options:
                report.update(fallback="invalid_model_selection",actual_method="B2" if method=="B3" else "adaptive")
            else:
                report["model_proposal"]=answer
                if answer=="abstain":
                    report.update(bounds=None,detected=None,interval_s=None)
                    status="insufficient_evidence"
        report["initial_points"]=[p for p in MAIN if p in seen]
        report["contradicting_evidence_ids"]=sorted({item[1] for p in conflicts for item in evidence.get(p,{}).values()})
        report["resolution"]=("uncertain" if len(report["candidates"])>1 or
            kind=="E3" and report["bounds"]==["P1","P3"] else "confirmed_by_evidence" if report["bounds"]
            else "not_applicable" if report["detected"] is False else "insufficient_evidence")
        report.update(status=status,refs=sorted(refs),missing=sorted(missing),conflicts=sorted(conflicts),
                      query_count=calls, elapsed_ms=round(1000*(perf_counter()-begin),3))
        if controlled and report["abstention"]:
            report["resolution"]="uncertain" if report["causes"] else "insufficient_evidence"
            if status=="normal":
                report["resolution"]="not_applicable"
        if status in ("conflict","unaligned","insufficient_evidence","missing_upstream","not_measurable"):
            report["next_checks"].append("复核取点、节目版本、时间锚点及缺测区间")
        if missing:
            report["next_checks"].append("检查已有原件与权限，缺少的历史记录须另轮复测")
        if ablation=="no_abstention" and status not in ("normal","no_transition") and not report["bounds"]:
            report["forced_baseline"]=True
            report["bounds"]=path[-2:] if len(path)>=2 else None
            report["detected"]=True
        return report

    if method in ("agent","B3") and not planner:
        report.update(actual_method="adaptive" if method=="agent" else "B2",fallback="model_unavailable")
    if not study["verified"] or study["basis"]=="unverified" or kind=="E3" and not study["timing_verified"]:
        return finish("unaligned")
    if controlled and (kind!="E1" or path!=AUDIO or ablation!="none"):
        return finish("unaligned")
    effective=report["actual_method"]
    if ablation=="fixed":
        effective="B2"
        report["actual_method"]="B2"
    if ablation=="no_route":
        path=list({"E1":AUDIO,"E2":VIDEO,"E3":MAIN}[kind])
    if kind=="E3" and ablation=="no_alignment":
        return finish("not_measurable")

    def read(point,extra=False):
        nonlocal calls
        if point in seen or point in hidden:
            return
        seen.add(point)
        if extra:
            calls+=1
        then=perf_counter()
        rows=get(point)
        valid=[]
        records={}
        evidence[point]=records
        support=[]
        for row in rows:
            if row["validity"]!="valid":
                continue
            t=row["trial_offset_s"] if ablation=="no_alignment" else row["content_s"]
            if not start<=t<=end:
                continue
            value=row["value"]
            if row["metric"]==metric:
                if (kind!="E3" and type(value) is not bool) or (kind=="E3" and type(value) not in (int,float)):
                    continue
                if t in records and records[t][0]!=value:
                    conflicts.add(point)
                records[t]=(value,row["evidence_id"],row["clock_error_ms"]/1000)
                valid.append(row["evidence_id"])
            elif row["metric"] in ("channel_on","audio_on","afv","source_selected","outputActive",
                    "outputReconnecting","outputCongestion","outputSkippedFrames","backlog_bytes",
                    "queue_drops","tx_bps","probe_rtt_ms","send_bps","interface_up","level"):
                support.append((t,row))
        if support:
            last={}
            for _,r in sorted(support,key=lambda a:a[0]):
                last[r["metric"]]=dict(value=r["value"],unit=r["unit"],ref=r["evidence_id"])
            facts[point]=last
            valid.extend(v["ref"] for v in last.values())
        if not valid:
            missing.add(point)
        observations[point]=dict(samples=len(records),negative=sum(v[0] is False for v in records.values()),
                                 state=facts.get(point,{}))
        refs.update(valid)
        if extra:
            trace.append(dict(point=point,metric=metric if point in path else "state",window_s=[start,end],
                              cost=1,refs=valid,elapsed_ms=round(1000*(perf_counter()-then),3),
                              result="ok" if valid else "unavailable"))

    for p in (["P3"] if effective=="B0" else MAIN):
        read(p)
    if method in pilot.METHODS:
        report["observations"]=observations
        if conflicts:
            return finish("conflict")
        if kind=="E2":
            reference_unavailable=study["quality"].get("V0",{}).get("status")=="unavailable"
            status=pilot.picture(report,evidence,path,set(hidden)|({"V0"} if reference_unavailable else set()),
                                 limits,read,conflicts)
            report["unqueried"]=[p for p in ("V1","V2") if p in path and p not in seen and p not in hidden]
            if status=="intent_unknown":
                report["next_checks"].append("仅可比较各点的匹配标记，请核实独立节目意图 V0。")
            if "V0" in seen:
                report["reference_points"]=["V0"]
        else:
            status=pilot.latency(report,evidence,segments,limits["baseline_noise_s"],read,hidden)
            report["unqueried"]=[p for p in ("D1","N1") if p not in seen and p not in hidden]
        return finish(status)
    extras=[p for p in path if p not in MAIN]
    if kind=="E3":
        extras=["D1","N1"]
    if kind=="E2" and ("V0" not in path or "V0" in hidden or
                       study["quality"].get("V0",{}).get("status")=="unavailable"):
        return finish("insufficient_evidence")
    available=[p for p in extras if p not in hidden]
    max_calls=0 if effective in ("B0","B1") or ablation=="no_aux" else len(available) if effective=="full" else budget
    model_tries=0

    def boundaries():
        lo,hi=-1,len(path)
        for i,p in enumerate(path):
            series=evidence.get(p,{})
            relevant=[v[0] for t,v in series.items() if t in negative]
            if not relevant or len(relevant)<len(negative)*limits["coverage"]:
                continue
            if all(relevant):
                lo=max(lo,i)
            elif not any(relevant):
                hi=min(hi,i)
        return lo,hi

    expected=study["expected_speech"]
    def intended(t):
        return kind!="E1" or any(a<=t<b for a,b in expected)
    negative={t for t,v in evidence.get("P3",{}).items() if v[0] is False and intended(t)}
    while not controlled and calls<max_calls and available:
        options=available.copy()
        if kind=="E3" and effective in ("adaptive","agent","B4"):
            d=delays(evidence,limits,start,end,segments)
            if not (d["d13"]["trend"] or {}).get("detected"):
                break
            if (d["d23"]["trend"] or {}).get("detected"):
                options.sort(key=lambda p:p!="N1")
            if calls and effective=="adaptive" and facts.get(trace[-1]["point"]):
                break
        if effective in ("adaptive","agent","B4") and kind!="E3":
            if not negative:
                break
            lo,hi=boundaries()
            options=[p for p in options if lo<path.index(p)<hi]
            if not options:
                break
            # Minimax split, with deterministic tie breaking. B4 uses midpoint only.
            options.sort(key=lambda p:(max(hi-path.index(p),path.index(p)-lo),p))
            if effective!="B4":
                options.sort(key=lambda p:study["quality"].get(p,{}).get("status")=="unavailable")
        if effective=="agent" and planner and model_tries<budget:
            model_tries+=1
            chosen=planner("query",kind,observations,options)
            if chosen in options:
                options.remove(chosen)
                options.insert(0,chosen)
            else:
                report.update(fallback="invalid_model_plan",actual_method="adaptive")
                effective="adaptive"
        read(options[0],True)
        available.remove(options[0])
    report["observations"]=observations
    report["unqueried"]=available
    if conflicts:
        return finish("conflict")
    if kind=="E3":
        curves=delays(evidence,limits,start,end,segments)
        report["delays"]=curves
        trend=curves["d13"]["trend"]
        if trend is None:
            return finish("not_measurable")
        report.update(detected=trend["detected"],interval_s=trend.get("interval_s"))
        if not trend["detected"]:
            return finish("normal")
        segments=[key for key in ("d12","d23") if (curves[key]["trend"] or {}).get("detected")]
        report["candidates"]=[["P1","P2"] if key=="d12" else ["P2","P3"] for key in segments] or [["P1","P3"]]
        both=all(curves[k]["trend"] is not None for k in ("d12","d23"))
        if ablation=="no_route":
            report["candidates"]=[]
            return finish("insufficient_evidence")
        report["bounds"]=report["candidates"][0] if len(segments)==1 and both else ["P1","P3"]
        report["next_checks"].append("结合 P2 采集边界、D1 积压和 N1 队列复核，排除采集端积压")
        return finish("interval")

    p3=evidence.get("P3",{})
    if not p3:
        return finish("insufficient_evidence")
    negative={t for t in negative if intended(t)}
    if not any(intended(t) for t in p3):
        if kind=="E1" and expected:
            report["detected"]=False
            return finish("no_transition")
        return finish("insufficient_evidence")
    groups=runs(negative,limits["max_gap_s"])
    # A positive observation between two negatives breaks the episode.
    for t in sorted(t for t,x in p3.items() if x[0] or not intended(t)):
        for i,g in enumerate(groups):
            if g[0]<t<g[-1]:
                groups[i:i+1]=[[v for v in g if v<t],[v for v in g if v>t]]
                break
    episodes=[[g[0],min(end,g[-1]+1)] for g in groups if
              g[-1]-g[0]+1>=limits["min_duration_s"] or study["basis"]=="mock_assumption" and len(p3)==1]
    report["events"]=episodes
    target=sum(max(0,min(b,end)-max(a,start)) for a,b in expected) if kind=="E1" else end-start
    times=sorted(t for t in p3 if intended(t) and t<end)
    covered=sum(min(1,end-t,times[i+1]-t if i+1<len(times) else 1) for i,t in enumerate(times))
    report["coverage"]=min(1,covered/max(1,target))
    if not episodes:
        if report["coverage"]<limits["coverage"] and study["basis"]!="mock_assumption":
            return finish("insufficient_evidence")
        report["detected"]=False if not negative else None
        return finish("normal" if not negative else "insufficient_evidence")
    event=max(episodes,key=lambda g:g[1]-g[0])
    report.update(interval_s=event,detected=True)
    negative={t for t in negative if event[0]<=t<event[1]}
    if controlled:
        if method=="e1_pyrca":
            report["model_executed"]=False
        def speech(point):
            series=evidence.get(point,{})
            matched=[series[t] for t in sorted(negative) if t in series]
            states={r[0] for r in matched}
            if len(states)>1:
                conflicts.add(point)
            usable=len(states)==1 and len(matched)>=len(negative)*limits["coverage"]
            if not usable and point in seen:
                missing.add(point)
            return matched[0][0] if usable else None

        main={p:speech(p) for p in MAIN}
        report["sequence"]=list(main.items())
        if conflicts:
            return finish("conflict")
        if any(v is None for v in main.values()):
            return finish("insufficient_evidence")
        if any(main.values()):
            report["abstention"]="outside_scope"
            return finish("outside_scope")
        values={}
        while calls<budget and available:
            point=e1.choose(method,available,values,budget-calls)
            if point is None:
                break
            read(point,True)
            available.remove(point)
            values[point]=speech(point)
            trace[-1].update(value=values[point], compatible=e1.compatible(values),
                             result="conflict" if point in conflicts else
                             "unavailable" if values[point] is None else "ok")
        ordered=[(p,values.get(p)) for p in e1.AUX]+list(main.items())
        report["sequence"]=ordered
        report["event_refs"]={p:[evidence[p][t][1] for t in sorted(negative) if t in evidence[p]]
                              for p in evidence}
        if conflicts:
            return finish("conflict")
        report.update(e1.infer(method,values,model))
        if method=="e1_pyrca":
            report["model_executed"]=bool(report["scores"])
        if report["abstention"]=="conflict":
            conflicts.update(p for p,v in values.items() if v is not None)
            return finish("conflict")
        if report["abstention"]:
            report["next_checks"].append("证据未支持单一归因，复核辅助点与采集有效性")
    ordered=[]
    for p in path:
        series=evidence.get(p,{})
        vals={series[t][0] for t in negative if t in series}
        if len(vals)>1:
            conflicts.add(p)
        enough=sum(t in series for t in negative)>=len(negative)*limits["coverage"]
        value=next(iter(vals)) if enough and len(vals)==1 else None
        if any(v is False for _,v in ordered) and value is True:
            conflicts.add(p)
        ordered.append((p,value))
    report["sequence"]=ordered
    if conflicts:
        return finish("conflict")
    status,bounds=locate(ordered,True)
    if bounds:
        i,j=map(path.index,bounds)
        report["bounds"]=list(bounds)
        report["candidates"]=[path[k:k+2] for k in range(i,j)]
        report["boundary_refs"]=[evidence[p][t][1] for p in bounds for t in sorted(negative) if t in evidence[p]]
        if j-i>1:
            report["next_checks"].append("核实区间内的缺失观测点，不能确认单一原因")
    if ablation=="no_route" and bounds:
        report.update(bounds=None,candidates=[])
        status="insufficient_evidence"
    return finish(status)
