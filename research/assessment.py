"""Read-only service boundary. Every point access goes through the selected trial."""
from datetime import datetime, timezone
import hashlib
import http.client
import json
import os

import e1
import pilot
import pyrca_adapter
from prepare import check
from study import POINTS, finite, metadata
from rules import diagnose, METHODS, ABLATIONS, METRICS


def planner_from_env():
    # Deliberately local and opt-in. Never send filenames, raw media, prompts from operators or labels.
    model=os.environ.get("LIVEASSISTANT_LOCAL_MODEL")
    if not model:
        return None
    try:
        port=int(os.environ.get("LIVEASSISTANT_MODEL_PORT","11434"))
        if not 0<port<65536:
            return None
    except ValueError:
        return None
    def choose(task,kind,facts,options):
        request=dict(model=model,temperature=0,stream=False,max_tokens=64,
            messages=[dict(role="system",content='Return JSON {"choice":"..."} choosing one item from options. '
                'For query choose the most discriminating next observation. For select endorse the supported observation or abstain when unreliable.'),
                dict(role="user",content=json.dumps(dict(task=task,kind=kind,facts=facts,options=options)))])
        for _ in range(2):
            client=http.client.HTTPConnection("127.0.0.1",port,timeout=4)
            try:
                client.request("POST","/v1/chat/completions",json.dumps(request),{"Content-Type":"application/json"})
                response=client.getresponse()
                if response.status!=200:
                    break
                answer=json.loads(response.read(65536))["choices"][0]["message"]["content"]
                plan=json.loads(answer)
                if set(plan)=={"choice"} and plan["choice"] in options:
                    return plan["choice"]
                request["messages"].append(dict(role="user",content="Invalid. Choose exactly one of the listed options."))
            except (OSError,ValueError,KeyError,IndexError,TypeError,http.client.HTTPException):
                return None
            finally:
                client.close()
        return None
    return choose


def context_hash(info):
    return hashlib.sha256(json.dumps(info,sort_keys=True).encode()).hexdigest() if info else ""


def load(con,trial):
    row=con.execute("SELECT body FROM studies WHERE tid=?",(trial["trial_id"],)).fetchone() if has_table(con,"studies") else None
    if not row:
        if trial["mode"]=="REPLAY":
            raise PermissionError("missing authorization")
        return None
    info=json.loads(row[0])
    check(info["sha256"]==trial["sha256"],"evidence changed")
    if trial["mode"]=="REPLAY" and datetime.fromisoformat(info["authorized_until"])<=datetime.now(timezone.utc):
        raise PermissionError("expired")
    return info


def parameters(params):
    p=params.copy()
    a,b=float(p.pop("start_s")),float(p.pop("end_s"))
    check(finite(a) and finite(b) and 0<b-a<=600,"invalid window")
    kind=p.pop("kind","E1")
    method=p.pop("method","adaptive")
    required_kind,required=pilot.METHODS.get(method, ("E1",2 if method in e1.TWO else 3))
    raw=p.pop("budget",required)
    check(str(raw) in tuple("012345678"),"invalid budget")
    budget=int(raw)
    if method in e1.METHODS or method in pilot.METHODS:
        check(kind==required_kind and budget==required and p.get("ablation","none")=="none","invalid protocol options")
    hidden=p.pop("hide","")
    hidden=set(hidden.split(",")) if hidden else set()
    ablation=p.pop("ablation","none")
    check(not p and kind in METRICS and method in METHODS+e1.METHODS+tuple(pilot.METHODS) and ablation in ABLATIONS and
          0<=budget<=8 and hidden<=POINTS,"invalid options")
    return kind,a,b,method,budget,hidden,ablation


def has_table(con,name):
    return bool(con.execute("SELECT 1 FROM sqlite_master WHERE type='table' AND name=?",(name,)).fetchone())


def assess(con,trial,params,planner=None,*,variant="clean"):
    kind,start,end,method,budget,hidden,ablation=parameters(params)
    check(variant=="clean" or (trial["mode"]=="MOCK" and method in e1.METHODS and
          variant in e1.VARIANTS),"invalid perturbation")
    tid=trial["trial_id"]
    info=load(con,trial)
    context_id=context_hash(info)
    if not info:
        # v1.0 fixture has six verified mock points, with 3 isolated review windows.
        demo=trial["mode"]=="MOCK" and trial["sha256"]=="573b026cd7a9786b458b3c6dd1ce8ae7b7c832737021992507559d2f94335942"
        info=metadata(dict(program_id="demo",target_id="demo",material_id="demo",graph_rev="g1",
            stream_session_id="demo",scene="demo",split="demo",verified=demo,timing_verified=False,
            duration_s=70,threshold_rev="mock",expected_speech=[[0,70]],trial_start_utc="2026-01-01T00:00:00Z"))
        if demo:
            info["basis"]="mock_assumption"
    mapped=has_table(con,"content_times")
    def get(point):
        check(point not in hidden and point in POINTS, "hidden point")
        metric=METRICS[kind]
        column="e.t" if not mapped or ablation=="no_alignment" else "coalesce(c.t,e.t)"
        if method in e1.METHODS or (method in pilot.METHODS and point not in ("D1","N1")):
            if not mapped:
                return
            column="c.t"
        mapping="LEFT JOIN content_times c ON e.tid=c.tid AND e.id=c.id" if mapped else ""
        sql=f"""SELECT e.body, {column} AS content FROM evidence e
            {mapping}
            WHERE e.tid=? AND e.point=? AND {column} BETWEEN ? AND ?
            AND e.metric IN (?, 'voice_activity','channel_on','audio_on','afv','outputActive',
            'outputReconnecting','outputCongestion','outputSkippedFrames','backlog_bytes','queue_drops',
            'tx_bps','send_bps','probe_rtt_ms','interface_up','level','source_selected')
            ORDER BY content,e.id LIMIT 12001"""
        rows=con.execute(sql,(tid,point,start,end,metric)).fetchall()
        check(len(rows)<=12000,"narrow the window")
        for body,t in rows:
            r=json.loads(body)
            if r["metric"]=="voice_activity" and trial["mode"]=="MOCK" and method not in e1.METHODS:
                r["metric"]="target_speech"
            if r["metric"]==metric and trial["mode"]=="REPLAY":
                if r["measurement_method"] not in {"E1":("reviewed_v1","reference_v1"),"E2":("reviewed_v1","dhash_v1"),
                                                   "E3":("anchor_v1",)}[kind]:
                    continue
            if method in pilot.METHODS and point not in ("D1","N1") and r["metric"]!=metric:
                continue
            if method in e1.METHODS:
                if r["metric"]!=metric or point not in info["paths"]["E1"]:
                    continue
                if point in e1.AUX:
                    if variant=="lost_"+point or variant=="group_loss":
                        continue
                    if variant=="flip_A2" and point=="A2" and type(r["value"]) is bool:
                        r["value"]=not r["value"]
                    if variant=="conflict" and point in ("A1","A3"):
                        r["value"]=point=="A3"
            # Normalize common tiny PTS rounding differences only for matching keys.
            r["content_s"]=round(t,6)
            yield r
    result=diagnose(info,get,kind,start,end,method,budget,hidden,ablation,planner,pyrca_adapter.predict)
    if method in e1.METHODS:
        result["variant"]=variant
    result.update(dict(trial),context_sha256=context_id)
    if planner and method in ("agent","B3"):
        result["model"]=os.environ.get("LIVEASSISTANT_LOCAL_MODEL","test")
    return result


def playback(con,trial,params):
    info=load(con,trial)
    if not info:
        return dict(**trial,context_sha256="",clips=[],anchors=[],quality={},basis="unverified")
    start=float(params.pop("start_s",0))
    end=float(params.pop("end_s",start+600))
    check(not params and finite(start) and finite(end) and 0<end-start<=600, "invalid window")
    return dict(**trial,context_sha256=context_hash(info),
                clips=info["clips"],anchors=[a for a in info["anchors"] if start-2<=a["content_s"]<=end+2],
                scene=info["scene"],paths=info["paths"],duration_s=info["duration_s"],basis=info["basis"],quality=info["quality"],
                max_gap_s=info["limits"]["max_gap_s"],graph_rev=info["graph_rev"])
