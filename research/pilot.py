"""Versioned E2/E3 pilot protocols. Only aligned, authorized observations enter here."""
from collections import defaultdict
from math import floor
from statistics import median

from study import MAIN

METHODS = {"e2_intent": ("E2", 1), "e3_window_1": ("E3", 1), "e3_window_2": ("E3", 2)}
WINDOW = 30
MIN_BINS = 24


def _state(series, times, coverage):
    values = [series[t][0] for t in times if t in series]
    if not values or len(values) < len(times) * coverage:
        return None
    if len(set(values)) > 1:
        return "mixed"
    return values[0]


def picture(report, evidence, path, hidden, limits, read, conflicts):
    """V0 supplies the independent reference. V1/V2 are the only billable points."""
    start, end = report["window_s"]
    report.update(protocol_version="e2-intent-1.0", intent_verified=False, source_candidates=[])
    p3 = evidence.get("P3", {})
    times = sorted(t for t in p3 if start <= t < end)
    coverage = limits["coverage"]
    if not times or conflicts:
        return "conflict" if conflicts else "insufficient_evidence"
    # Record only differences in available comparison flags. Equal negative flags
    # do not prove two frames have the same identity.
    report["different_flags"] = [
        [left, right] for left, right in zip(MAIN, MAIN[1:])
        if any(evidence[left][t][0] != evidence[right][t][0]
               for t in times if t in evidence.get(left, {}) and t in evidence.get(right, {}))]
    if "V0" not in path or "V0" in hidden:
        return "intent_unknown"
    read("V0")
    if conflicts:
        return "conflict"
    spans = []
    previous_negative = False
    for t in times:
        if p3[t][0] is False:
            if not previous_negative or t - spans[-1][-1] > limits["max_gap_s"]:
                spans.append([])
            spans[-1].append(t)
        previous_negative = p3[t][0] is False
    if spans:
        times = max(spans, key=lambda g: min(end, g[-1]+1)-g[0])
        stop = min(end, times[-1]+1)
        if stop-times[0] < limits["min_duration_s"]:
            return "insufficient_evidence"
        report["interval_s"] = [times[0], stop]
    left, right = report["interval_s"] or [start, end]
    seconds = sum(min(1, right-t, times[i+1]-t if i+1 < len(times) else 1)
                  for i, t in enumerate(times))
    if seconds < coverage * (right-left):
        return "insufficient_evidence"
    reference = _state(evidence["V0"], times, coverage)
    if reference is not True:
        return "intent_unknown"
    report["intent_verified"] = True
    if not spans:
        report["detected"] = False
        return "normal"

    report["detected"] = True
    values = {p:_state(evidence.get(p, {}), times, coverage) for p in MAIN}
    if "mixed" in values.values() or (values["P1"] is False and values["P2"] is True):
        return "conflict"
    if values["P1"] is None or values["P2"] is None:
        return "insufficient_evidence"
    if values["P2"] is True:
        report.update(bounds=["P2","P3"], candidates=[["P2","P3"]])
        return "interval"
    point = "V2" if values["P1"] else "V1"
    value = None
    if point in path and point not in hidden:
        read(point, True)
        value = _state(evidence[point], times, coverage)
        if conflicts or value == "mixed":
            report["query_log"][-1]["result"] = "conflict"
            return "conflict"
        report["query_log"][-1].update(value=value, result="ok" if value is not None else "unavailable")
    report["sequence"] = [(p, {"V0":True, **values, point:value}.get(p)) for p in path]
    report["event_refs"] = {p:[series[t][1] for t in times if t in series]
                            for p,series in evidence.items()}
    if point == "V1":
        if value is not True:
            report["next_checks"].append("导播前信号尚未核实，不能确定导播误选。")
            return "missing_upstream"
        options = [("V01", ["V1","P1"])]
    else:
        options = [("V02", ["P1","V2"]), ("V03", ["V2","P2"])]
        if value is not None:
            options = [options[int(value)]]
        else:
            report["next_checks"].append("缺少编码前输入 V2，不能区分输入替换与编码器内部选源。")
    report["source_candidates"] = [code for code,_ in options]
    report["candidates"] = [pair for _,pair in options]
    report["bounds"] = [options[0][1][0], options[-1][1][1]]
    return "interval"


def _bins(left, right, start, end, segments):
    """One vote per second. Reject missing anchors and non-monotonic clocks."""
    buckets = defaultdict(list)
    last = None
    for t in sorted(left.keys() & right.keys()):
        if not start <= t < end or t not in segments:
            continue
        a, b = left[t], right[t]
        err = a[2]+b[2]
        valid = b[0]-a[0] >= -err
        if last and last[0] == segments[t]:
            valid = valid and a[0]>last[1] and b[0]>last[2]
        last = (segments[t], a[0], b[0])
        buckets[floor(t-start)].append((b[0]-a[0], err, segments[t], valid))
    return {i:(median(x[0] for x in rows), max(x[1] for x in rows), rows[0][2])
            for i,rows in buckets.items() if all(x[3] and x[2]==rows[0][2] for x in rows)}


def _window(bins, offset, start, noise):
    samples = [(i, bins[i]) for i in range(offset, offset+WINDOW) if i in bins]
    if len(samples)<MIN_BINS or len({x[2] for _,x in samples}) != 1:
        return None
    def group(a,b):
        return [x[0] for i,x in samples if offset+a<=i<offset+b]
    first, last = group(0,5), group(25,30)
    if not first or not last:
        return None
    centers = [median(group(i,i+10)) for i in (0,10,20)]
    change = median(last)-median(first)
    slope = median((v[0]-u[0])/(j-i) for n,(i,u) in enumerate(samples) for j,v in samples[n+1:])
    err = max(x[1] for _,x in samples)
    threshold = max(noise, 2*err)
    rising = all(b-a>threshold for a,b in zip(centers,centers[1:]))
    jump = max(v[0]-u[0] for (_,u),(_,v) in zip(samples,samples[1:]))
    # A step exactly at the middle can yield three increasing medians.
    detected = change>=3 and slope>0 and rising and jump<.75*change
    return dict(start_s=start+offset, end_s=start+offset+WINDOW, coverage=len(samples)/WINDOW,
                growth_s=change, slope=slope, medians_s=centers, detected=detected,
                interval_s=[start+offset,start+offset+WINDOW] if detected else None)


def latency(report, evidence, segments, noise, read, hidden):
    start, end = report["window_s"]
    bins, curves = {}, {}
    report.update(protocol_version="e3-window-1.0", delays=curves,
                  window_policy=dict(seconds=WINDOW, min_matched=MIN_BINS, growth_s=3))
    for key,a,b in (("d13","P1","P3"),("d12","P1","P2"),("d23","P2","P3")):
        points = _bins(evidence.get(a,{}),evidence.get(b,{}),start,end,segments)
        bins[key] = points
        curves[key] = dict(samples=[[start+i,x[0]] for i,x in sorted(points.items())],
                           coverage=len(points)/max(1, -floor(start-end)),
                           error_s=max((x[1] for x in points.values()),default=0),
                           comparable=bool(points),trend=None)
    # Choose the end-to-end window first. Never combine maxima from different events.
    windows = (_window(bins["d13"],i,start,noise) for i in range(floor(end-start)-WINDOW+1))
    best = max((w for w in windows if w),key=lambda w:(w["detected"],w["growth_s"]),default=None)
    if not best:
        return "not_measurable"
    offset = round(best["start_s"]-start)
    for key in curves:
        curves[key]["trend"] = _window(bins[key],offset,start,noise)
    report.update(detected=best["detected"], interval_s=best["interval_s"])
    if not best["detected"]:
        return "normal"
    parts = [curves[k]["trend"] for k in ("d12","d23")]
    options = [pair for trend,pair in zip(parts,(["P1","P2"],["P2","P3"])) if trend and trend["detected"]]
    if not all(parts) or not options:
        options = [["P1","P3"]]
    report["candidates"] = options
    report["bounds"] = options[0] if len(options)==1 else ["P1","P3"]
    order = ["N1","D1"] if report["bounds"]==["P2","P3"] else ["D1","N1"]
    for p in order:
        if p not in hidden and len(report["query_log"]) < report["budget"]:
            read(p, True)
    report["next_checks"].append("仅定位延时增长区段。核对编码积压、出口队列和 P2 采集位置后再判断反压。")
    return "interval"
