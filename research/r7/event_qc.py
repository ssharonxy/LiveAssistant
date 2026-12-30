"""Offline custodian checks for LiveAssist-RCA. No credentials, device access or publication."""
import argparse
import hashlib
import json
import math
import os
import re
from collections import Counter
from datetime import datetime, timezone
from pathlib import Path

POINTS = "A1 A2 A3 P1 P2 P3 V0 V1 V2 D1 N1".split()
MEDIA = POINTS[:9]
BOUNDARY = dict(zip(MEDIA, "pre_mute physical_output switcher_input pgm receiver playback reference switcher_input encoder_input".split()))
CODES = "A01 A02 A03 A04 A05 V01 V02 V03 L01 L02 N01 N02".split()
VERSION = "r7.1"


def require(ok, msg):
    if not ok:
        raise ValueError(msg)


def load(path):
    def unique(items):
        result = dict(items)
        require(len(result) == len(items), "duplicate JSON key")
        return result
    return json.loads(path.read_bytes(), object_pairs_hook=unique)


def save(path, value):
    with path.open("x", encoding="utf8") as f:
        json.dump(value, f, ensure_ascii=False, indent=2, allow_nan=False)
        f.write("\n")


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def number(x):
    return type(x) in (int, float) and math.isfinite(x)


def token(x):
    return isinstance(x, str) and re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,79}", x)


def utc(value):
    t = datetime.fromisoformat(value)
    require(t.tzinfo is not None, "timezone missing")
    return t.astimezone(timezone.utc)


def identity(row):
    require(re.fullmatch(r"S[0-9]+", row["session_id"]) and re.fullmatch(r"T[0-9]+", row["trial_id"]), "non-neutral IDs")
    return dict(version=VERSION, session_id=row["session_id"], trial_id=row["trial_id"])


def forms(row):
    common = identity(row)
    points = {p:dict(status="unknown", reason=None, boundary=None, collector_id=None,
                     source_id=None, recorder_group=None, channel=None, boundary_ref=None,
                     sync_ref=None, offset_start_ms=None, offset_end_ms=None,
                     uncertainty_ms=None, drops=None, quality_ref=None) for p in POINTS}
    event = dict(**common, split=row["split"], scene=row["scene"], material_id=row["material_id"],
                 lineage_id=row["trial_id"], material_group=None, speaker_group=None,
                 acquisition=None, fault_origin=None, real_device=None, real_route=None,
                 graph_rev=None, route_ref=None, stream_session_id=None, same_session_ref=None,
                 independent_playback_ref=None, speech_cue_ref=None, speaker_ref=None,
                 intent_ref=None, delay_check_ref=None, receipt_sha256=None,
                 rights=dict(grant_ref=None, capture=False, research=False, expires_utc=None,
                             release_media=False, release_features=False, release_labels=False,
                             withdrawal_ref=None), points=points)
    truth = dict(**common, planned=None, actual_action_ref=None, operator=None, reviewer=None,
                 attempt_s=None, effective_s=None, restored_s=None, recovery_ref=None,
                 protection="unknown", protection_ref=None, impact="unknown", symptom_content_s=None,
                 stable_content_s=None, root_cause=None, cause_ref=None, symptom_ref=None,
                 adjudication="pending", disagreement_ref=None, disposition="unresolved", reason=None)
    return event, truth


def separate(a,b):
    x,y=a.resolve(),b.resolve()
    require(not x.is_relative_to(y) and not y.is_relative_to(x), "separate roots required")


def init(schedule, events, private):
    separate(events,private)
    rows = load(schedule)
    require(rows and not events.exists() and not private.exists(), "use new roots and nonempty schedule")
    require(len({r["trial_id"] for r in rows}) == len(rows), "duplicate trial")
    records = [forms(r) for r in rows]
    for dest in (events,private):
        dest.mkdir(mode=0o700,parents=True)
    for event,truth in records:
        save(events/(event["trial_id"]+".json"),event)
        save(private/(truth["trial_id"]+".json"),truth)
    return {"registered":len(rows)}


def inspect_archive(root):
    """Verify Writer.seal output, including media and nested Agent A bundles."""
    checks = root/"checksums.json"
    require(not root.is_symlink() and not checks.is_symlink(),"unsafe archive")
    files = load(checks)
    actual=set()
    for f in root.rglob("*"):
        require(not f.is_symlink(),"linked evidence")
        if f.is_file() and f!=checks:
            actual.add(f.relative_to(root).as_posix())
    require(actual==set(files) and {"manifest.json","study.json","evidence.jsonl"}<=actual,"archive membership")
    for name,h in files.items():
        require(sha(root/name)==h,"file digest mismatch")
    m,s=load(root/"manifest.json"),load(root/"study.json")
    identity(m)
    require(m["mode"] in ("MOCK","REPLAY") and m["sha256"]==files["evidence.jsonl"]==s["sha256"],"manifest mismatch")
    require(s["version"]=="rca-1.0" and number(s["duration_s"]) and s["duration_s"]>0,"study")
    counts=Counter()
    forbidden={"planned","root_cause","cause_ref","condition","fault_origin","operator","effective_s","disposition"}
    def clean(obj):
        if isinstance(obj,dict):
            require(not forbidden.intersection(obj),"label in replay")
            for val in obj.values():
                clean(val)
        elif isinstance(obj,list):
            for val in obj:
                clean(val)
    clean(m)
    clean(s)
    with (root/"evidence.jsonl").open() as f:
        for line in f:
            e=json.loads(line)
            clean(e)
            require(all(e[k]==m[k] for k in ("session_id","trial_id")),"foreign evidence")
            if e["validity"]=="valid":
                counts[e["point_id"]]+=1
    tracks={}
    for fn in sorted(root.glob("media/*/media.json")):
        info=load(fn)
        require(info["collector_id"]==fn.parent.name and all(info[k]==m[k] for k in ("session_id","trial_id"))
                and all(info[k]==s[k] for k in ("graph_rev","stream_session_id"))
                and utc(info["trial_start_utc"])==utc(s["start_utc"])
                and info["mode"]==("LIVE" if m["mode"]=="REPLAY" else "MOCK"),"foreign media")
        for tr in info["tracks"]:
            p=tr["point_id"]
            require(p in MEDIA and p not in tracks,"invalid media point")
            for part in tr.get("segments") or []:
                name=part["name"]
                require(Path(name).name==name and files.get(f"media/{fn.parent.name}/{p}/{name}")==part["sha256"],"media mismatch")
            tracks[p]=(fn.parent.name,tr)
    return m,s,counts,tracks,sha(checks)


def archive_summary(root):
    m,s,counts,tracks,receipt=inspect_archive(root)
    return {**identity(m),"mode":m["mode"],"split":s["split"],"valid_rows":dict(counts),
            "tracks":sorted(tracks),"receipt_sha256":receipt,"release_authorized":False}


def interval(v,d):
    return isinstance(v,list) and len(v)==2 and all(map(number,v)) and 0<=v[0]<v[1]<=d


def assess(event,truth,root,now=None):
    m,s,counts,tracks,receipt=inspect_archive(root)
    require(identity(m)==identity(event)==identity(truth) and event["version"]==truth["version"]==VERSION,"wrong event")
    require(all(event[k]==s[k] for k in ("material_id","split","scene","graph_rev","stream_session_id")),"study mismatch")
    require(event["split"] in ("development","blind","pilot","demo"),"unknown split")
    require(receipt==event["receipt_sha256"],"compare with separately retained receipt")
    require((m["mode"]=="MOCK")== (event["acquisition"]=="mock"),"origin mismatch")
    require(event["acquisition"] in ("mock","rehearsal","production","offline"),"acquisition")
    origin=event["fault_origin"]
    require(origin in ("injected","natural","synthetic","control","unknown"),"fault origin")
    require(origin!="injected" or event["acquisition"]=="rehearsal","injection outside rehearsal")
    require(m["mode"]!="MOCK" or origin in ("synthetic","control"),"mock origin")
    require(set(event["points"])==set(POINTS),"point inventory")
    flags=[]
    def gate(ok,reason):
        if not ok:
            flags.append(reason)
    if m["mode"]=="MOCK":
        flags.append("mock_only")
    gate(event["real_device"] is True and event["real_route"] is True and token(event["route_ref"]),"route")
    gate(event["acquisition"] in ("production","rehearsal") and origin in ("injected","natural","control"),"field_origin")
    rights=event["rights"]
    now=now or datetime.now(timezone.utc)
    gate(rights["capture"] is True and rights["research"] is True and token(rights["grant_ref"])
         and token(rights["withdrawal_ref"]) and rights["expires_utc"] and s.get("authorized_until")
         and now<min(utc(rights["expires_utc"]),utc(s["authorized_until"])),"permission")
    gate(s["verified"] is True and s["timing_verified"] is True and s["anchors"] and
         s["basis"] in ("reviewed","fingerprint"),"alignment")
    gate(token(event["material_group"]) and token(event["lineage_id"]),"grouping")
    code=truth["planned"]
    if origin=="synthetic":
        flags.append("synthetic_only")
    require(code in CODES or code is None,"unknown plan code")
    require(truth["impact"] in ("yes","no","unknown") and truth["protection"] in
            ("none","activated","not_applicable","unknown"),"invalid state")
    require(truth["disposition"] in ("triggered","normal","protected","failed","other","unresolved","not_collected"),"outcome")
    gate(truth["adjudication"]=="confirmed" and token(truth["operator"]) and token(truth["reviewer"])
         and truth["operator"]!=truth["reviewer"] and token(truth["symptom_ref"]),"independent_review")
    gate(truth["protection"]!="unknown" and (truth["protection"]!="activated" or token(truth["protection_ref"])),"protection")
    d=s["duration_s"]
    cause=truth["root_cause"]
    if truth["disposition"] in ("failed","other","protected","unresolved","not_collected"):
        gate(token(truth["reason"]),"missing_disposition_reason")
    if origin=="control":
        gate(code in ("N01","N02") and cause is None and truth["impact"]=="no" and truth["disposition"]=="normal","control")
    else:
        gate(token(cause) and token(truth["cause_ref"]) and truth["cause_ref"]!=truth["symptom_ref"]
             and token(truth["recovery_ref"]),"cause_or_recovery")
        gate(truth["impact"]=="yes" and interval(truth["symptom_content_s"],d)
             and truth["disposition"]=="triggered","no_confirmed_symptom")
    if origin=="injected":
        a,b,c=(truth[k] for k in ("attempt_s","effective_s","restored_s"))
        gate(all(map(number,(a,b,c))) and 0<=a<=b<c<=d and token(truth["actual_action_ref"]),"intervention")
        gate(cause==code and code in CODES[:10],"plan_deviation")
    if origin=="natural":
        gate(code is None,"natural_has_plan")
        flags.append("natural_separate")
    required=set(("P1","P2","P3"))
    if code in CODES[:5]+["N01"]:
        required.update(("A1","A2","A3"))
        gate(token(event["speech_cue_ref"]) and token(event["speaker_ref"]) and token(event["speaker_group"]),"speech_reference")
        if code in CODES[:4]:
            v=truth["stable_content_s"]
            gate(interval(v,d) and interval(truth["symptom_content_s"],d) and math.isclose(v[1]-v[0],5,abs_tol=1e-6)
                 and truth["symptom_content_s"][0]<=v[0] and v[1]<=truth["symptom_content_s"][1]
                 and any(a<=v[0] and v[1]<=b for a,b in s["expected_speech"]),"stable_window")
    if code in CODES[5:8]+["N01"]:
        required.update(("V0","V1","V2"))
        gate(token(event["intent_ref"]),"intent")
    if code in CODES[8:10]+["N02"]:
        required.update(("D1","N1"))
        gate(token(event["delay_check_ref"]),"independent_delay")
    gate(token(event["same_session_ref"]) and token(event["independent_playback_ref"]),"main_refs")
    for p,q in event["points"].items():
        require(q["status"] in ("valid","partial","unavailable","not_planned","unknown"),"status")
        if q["status"]!="valid":
            gate(token(q["reason"]),p+"_missing_reason")
            gate(p not in required,p+"_incomplete")
            continue
        gate(counts[p]>0 and all(token(q[k]) for k in ("collector_id","source_id","recorder_group",
             "boundary_ref","sync_ref","quality_ref","boundary","channel")),p+"_provenance")
        gate(all(number(q[k]) for k in ("offset_start_ms","offset_end_ms","uncertainty_ms"))
             and q["uncertainty_ms"]>=0 and type(q["drops"]) is int and q["drops"]==0,p+"_quality")
        if p in MEDIA:
            gate(p in tracks,p+"_media")
            if p not in tracks:
                continue
            cid,tr=tracks[p]
            gate(cid==q["collector_id"] and tr["source_id"]==q["source_id"] and tr["status"]=="valid"
                 and tr["verified"] is True and tr["boundary"]==q["boundary"]
                 and (tr["boundary"]==BOUNDARY[p] or p=="P2" and tr["boundary"]=="sender_copy")
                 and (p!="P2" or tr.get("same_session") is True)
                 and (p not in ("V0","P3") or tr.get("independent") is True),p+"_boundary")
            kinds={"audio","video"} if p.startswith("P") else {"video" if p.startswith("V") else "audio"}
            gate(tr["segments"] and all(kinds<={x["codec_type"] for x in part["streams"]}
                 for part in tr["segments"]) and not s["quality"][p].get("gaps"),p+"_tracks")
    if code in CODES[:4] and interval(truth["stable_content_s"],d):
        lo,hi=truth["stable_content_s"]
        for point in sorted(required):
            windows = [(a["segment"],a["content_s"]) for a in s["anchors"] if point in a["times"]
                       and point not in a.get("conflicts",[])]
            left=[(seg,t) for seg,t in windows if t<=lo]
            right=[(seg,t) for seg,t in windows if t>=hi]
            if not left or not right or left[-1][0]!=right[0][0]:
                flags.append(point+"_anchor_span")
            else:
                seq=[t for seg,t in windows if left[-1][1]<=t<=right[0][1]]
                gate(all(0<b-a<=s["limits"]["max_gap_s"] for a,b in zip(seq,seq[1:])),point+"_anchor_gap")
    if s["split"]=="demo":
        flags.append("demo_only")
    if s["split"]=="pilot":
        flags.append("pilot_only")
    return {**identity(m),"mode":m["mode"],"split":s["split"],"disposition":truth["disposition"],
            "flags":flags,"needs_manual_review":True,"release_authorized":False}


def audit_split(folder):
    ids=set()
    assigned={}
    warnings=set()
    splits=Counter()
    for path in sorted(folder.glob("T*.json")):
        r=load(path)
        tid=identity(r)["trial_id"]
        require(tid not in ids and path.stem==tid,"duplicate or renamed trial")
        ids.add(tid)
        split=r["split"]
        require(split in ("pilot","development","blind","demo"),"invalid split")
        splits[split]+=1
        for k in ("session_id","material_id","material_group","lineage_id","speaker_group"):
            if k=="speaker_group" and r[k] is None:
                warnings.add("speaker_unverified")
                continue
            require(token(r[k]),"missing "+k)
            if assigned.setdefault((k,r[k]),split)!=split:
                require(k=="speaker_group","split leakage: "+k)
                warnings.add("shared_speaker")
    require(ids,"no trials")
    return dict(counts=dict(splits),warnings=sorted(warnings),release_authorized=False)


def main():
    os.umask(0o077)
    p=argparse.ArgumentParser(description=__doc__)
    sub=p.add_subparsers(dest="cmd",required=True)
    for cmd,keys in {"init":"schedule events private","receipt":"archive","check":"archive events private",
                     "split":"events"}.items():
        action=sub.add_parser(cmd)
        for k in keys.split():
            action.add_argument(k,type=Path)
    a=p.parse_args()
    if a.cmd=="init":
        result=init(a.schedule,a.events,a.private)
    elif a.cmd=="receipt":
        result=archive_summary(a.archive)
    elif a.cmd=="split":
        result=audit_split(a.events)
    else:
        separate(a.events,a.private)
        for folder in (a.events,a.private):
            separate(a.archive,folder)
        m=load(a.archive/"manifest.json")
        tid=identity(m)["trial_id"]
        result=assess(load(a.events/(tid+".json")),load(a.private/(tid+".json")),a.archive)
    print(json.dumps(result,ensure_ascii=False,indent=2))
    if result.get("flags"):
        raise SystemExit(2)


if __name__=="__main__":
    main()
