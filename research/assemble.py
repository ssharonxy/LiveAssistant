"""Join Agent A + B once, before importing a trial into SQLite."""
import argparse
from collections import defaultdict
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import shutil
import tempfile

import features
from prepare import prepare, check, digest, write, IDENTITY
from study import metadata, Writer, validate, MAIN, POINTS, ID, AUDIO, VIDEO, finite


BOUNDARY={"P1":"pgm","P3":"playback","A1":"pre_mute","A2":"physical_output","A3":"switcher_input",
          "V0":"reference","V1":"switcher_input","V2":"encoder_input"}


def span(study,p,t):
    return next((s for s in study["quality"].get(p,{}).get("spans",[])
                 if s["start_s"]<=t<s["end_s"]),None)


def check_anchors(study):
    previous={}
    segment=0
    last=None
    for anchor in study["anchors"]:
        changed=anchor["segment"]!=last
        last=anchor["segment"]
        for p,t in anchor["times"].items():
            check(span(study,p,t),"anchor outside recorded media")
            if p in previous and any(previous[p]<=lo and t>=hi for lo,hi in study["quality"][p]["gaps"]):
                changed=True
            previous[p]=t
        segment+=int(changed)
        anchor["segment"]=segment


def collect(root, source, cfg, study, video, audio, clips, raw):
    source = source.resolve()
    meta = source/"media.json"
    check(not meta.is_symlink() and digest(meta)==json.loads((source/"checksums.json").read_bytes())["media.json"],
          "media manifest mismatch")
    info = json.loads(meta.read_bytes())
    check(all(info[k]==cfg[k] for k in IDENTITY) and
          datetime.fromisoformat(info["trial_start_utc"])==datetime.fromisoformat(cfg["trial_start_utc"]),
          "media belongs to another trial")
    cid = info["collector_id"]
    check(ID.fullmatch(cid), "invalid collector")
    dest = root/"media"/cid
    dest.mkdir(parents=True)
    shutil.copyfile(meta,dest/"media.json")
    for s in info["tracks"]:
        p=s["point_id"]
        check(p in POINTS and p not in study["quality"] and ID.fullmatch(s["source_id"]), "duplicate media point")
        check(s["status"] in ("valid","partial","unavailable") and ID.fullmatch(s["boundary"]), "bad track")
        q = dict(status=s["status"], spans=[], audio=False, video=False, segments=0, gaps=[], boundary=s["boundary"])
        study["quality"][p]=q
        if s["status"]=="unavailable":
            continue
        check(s["verified"] and ID.fullmatch(s["boundary"]), "unverified track")
        if p=="P2":
            check(s["same_session"] and s["boundary"] in ("receiver","sender_copy"), "invalid P2")
        else:
            check(s["boundary"]==BOUNDARY[p], "invalid physical boundary")
        if p in ("P3","V0"):
            check(s["independent"] is True, "independent source required")
        check(s["segments"],"missing segments")
        d=dest/p
        d.mkdir()
        previous = None
        for i,part in enumerate(s["segments"]):
            name=part["name"]
            check(re.fullmatch(r"[0-9-]+\.(mp4|mov|wav|mkv|webm|flv|ts)",name,re.I), "invalid segment")
            path=source/p/name
            check(not path.is_symlink() and path.resolve().is_relative_to(source), "unsafe media path")
            media=d/name
            shutil.copyfile(path, media)
            check(digest(media)==part["sha256"],"changed media")
            t,end = part["start_s"],part["end_s"]
            check(0<=t<end and (previous is None or t>=previous-.15),"invalid segment timing")
            if previous is not None and t>previous+.15:
                q["gaps"].append([previous,t])
            previous=end
            streams=part["streams"]
            v=next((x for x in streams if x["codec_type"]=="video"),None)
            a=next((x for x in streams if x["codec_type"]=="audio"),None)
            check(v or a,"no playable stream")
            q["spans"].append(dict(start_s=t,end_s=end,audio=bool(a),video=bool(v),
                  fps=v.get("avg_frame_rate") if v else None,bitrate_bps=round(media.stat().st_size*8/(end-t))))
            q.update(audio=q["audio"] or bool(a),video=q["video"] or bool(v),segments=i+1)
            features.packets(media,d/f"{i}.packets")
            frames=features.frames(media,v) if v else []
            levels=features.audio_features(media,a,vad=cfg.get("vad_model")) if a else []
            offset = min(float(z.get("start_time",0)) for z in (v,a) if z)
            for row in frames:
                row["t"]=max(0,t+row["pts_s"]-offset)
            for row in levels:
                row["t"]=max(0,t+row["offset_s"]+float(a.get("start_time",0))-offset)
            write(d/f"{i}.features.json",dict(video=frames,audio=levels))
            video[p].extend(frames)
            audio[p].extend(levels)
            if cfg.get("preview",False) and p in MAIN:
                tmp=clips/"building.mp4"
                features.preview(media,tmp,bool(v),bool(a))
                key=digest(tmp)
                tmp.replace(clips/(key+".mp4"))
                study["clips"].append(dict(id=key,point=p,start_s=t,end_s=end,audio=bool(a),video=bool(v)))
            raw.append((p,t,v,a,frames,levels,cid,s["source_id"],info["clock_error_ms"],str(media.relative_to(root))))


def assemble(output,cfg,bundles_a,bundles_b,review=None):
    check(not output.exists(), "output already exists")
    check(cfg["mode"] in ("MOCK","LIVE") and re.fullmatch("T[0-9]+",cfg["trial_id"]) and
          re.fullmatch("S[0-9]+",cfg["session_id"]), "invalid origin")
    if cfg["mode"]=="LIVE":
        check(cfg.get("replay_until") and datetime.fromisoformat(cfg["replay_until"])>datetime.now(timezone.utc),
              "current replay authorization required")
    check(finite(cfg["clock_error_ms"]) and ID.fullmatch(cfg["collector_id"]),"invalid clock or collector")
    study = metadata(cfg)
    output.parent.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        root=Path(tmp)/"archive"
        if bundles_a:
            prepare(bundles_a,root)
            context=json.loads((root/"context.json").read_bytes())
            check(all(all(c[k]==cfg[k] for k in IDENTITY) and
                      datetime.fromisoformat(c["trial_start_utc"])==datetime.fromisoformat(cfg["trial_start_utc"])
                      for c in context["collectors"].values()), "Agent A identity mismatch")
        else:
            root.mkdir()
            context={"references":{}}
        clips=root/"previews"
        clips.mkdir()
        check(bundles_a or bundles_b,"no input bundles")
        video,audio,raw = defaultdict(list),defaultdict(list),[]
        for bundle in bundles_b:
            collect(root,bundle,cfg,study,video,audio,clips,raw)
        error_ms=max([cfg["clock_error_ms"]]+[item[8] for item in raw])
        review=review or {}
        check(set(review)<= {"anchors","marks","reviewer_id"},"no truth fields in observation review")
        if review:
            check(ID.fullmatch(review["reviewer_id"]), "reviewer required")
        if review.get("anchors"):
            study.update(basis="reviewed",anchors=review["anchors"])
        elif study["timing_verified"]:
            study.update(basis="fingerprint",anchors=features.align(video,audio,error_ms*.002))
        validate(study)
        check_anchors(study)
        context["time_mapping"]={"b":"mono_ns derived from trial_offset_s; original collector clock in media.json"}
        if cfg.get("vad_model"):
            context["vad_sha256"]=digest(Path(cfg["vad_model"]))
        writer=Writer(root,cfg,study)
        try:
            for p,t,v,a,frames,levels,cid,sid,err,rel in raw:
                def emit(at,k,value,unit,**kw):
                    eid=writer.add(p,at,k,value,unit,"ffmpeg_v1",collector=cid,source=sid,error_ms=err,**kw)
                    context["references"][eid]=rel
                for key,val in (("audio_track",bool(a)),("video_track",bool(v))):
                    emit(t,key,val,"boolean")
                for f in frames:
                    if f["frame_delta"] is not None:
                        emit(f["t"],"frame_delta",f["frame_delta"],"gray",pts=f["pts"],base=f["time_base"])
                for r in levels:
                    for ch in r["channels"]:
                        if "vad" in ch:
                            emit(r["t"],"speech_probability_ch"+str(ch["channel"]),ch["vad"],"ratio")
                        for k in ("rms","peak","clip_ratio","active_fraction"):
                            emit(r["t"],k+"_ch"+str(ch["channel"]),ch[k],"ratio")
            for p in sorted(set(MAIN)-{item[0] for item in raw}):
                study["quality"].setdefault(p,{"status":"unavailable"})
                writer.add(p,0,"media_available",None,"boolean","inventory_v1")
            anchors = study["anchors"]
            sources={(x[0],x[1]):x for x in raw}
            def mapped(p,at,anchor,metric,val,unit,method,**kw):
                item=sources[p,span(study,p,at)["start_s"]]
                eid=writer.add(p,at,metric,val,unit,method,content=anchor["content_s"],
                      collector=item[6],source=item[7],error_ms=max(error_ms,anchor["error_s"]*1000),**kw)
                context["references"][eid]=item[-1]
            reviewed=set()
            for mark in review.get("marks",[]):
                check(set(mark)=={"point","content_s","metric","value"} and type(mark["value"]) is bool,
                      "invalid observation")
                p,t,k=mark["point"],mark["content_s"],mark["metric"]
                check(p in {"target_speech":AUDIO,"picture_match":VIDEO}.get(k,[]) and (p,t,k) not in reviewed,
                      "unsupported or duplicate observation")
                if k=="picture_match":
                    ref_at=features.interpolate(anchors,"V0",t,study["limits"]["max_gap_s"])
                    check(ref_at is not None and (span(study,"V0",ref_at) or {}).get("video"),"missing independent video")
                at=features.interpolate(anchors,p,t,study["limits"]["max_gap_s"])
                q=study["quality"].get(p,{})
                check(at is not None and q.get("audio" if k=="target_speech" else "video"),"missing reviewed media")
                check(q["boundary"] not in ("bus","meter","preview"),"status-only boundary")
                part=span(study,p,at)
                check(part and part["audio" if k=="target_speech" else "video"],"missing annotation stream")
                item=next((x for x in raw if x[0]==p and x[1]==part["start_s"]),None)
                check(item, "annotation outside segment")
                eid=writer.add(p,at,k,mark["value"],"boolean","reviewed_v1",content=t,error_ms=error_ms,
                               collector=item[6],source=item[7])
                context["references"][eid]=item[-1]
                reviewed.add((p,t,k))
            for anchor in anchors:
                t=anchor["content_s"]
                for p,at in anchor["times"].items():
                    if p in MAIN and study["timing_verified"] and study["quality"].get(p,{}).get("segments"):
                        mapped(p,at,anchor,"arrival_s",at,"s","anchor_v1")
                # Compare the independent expected source only on aligned material.
                for p,at in anchor["times"].items():
                    if p not in VIDEO or "V0" not in anchor["times"] or not video.get("V0") or not video.get(p) or (p,t,"picture_match") in reviewed:
                        continue
                    ref=nearest(video["V0"],anchor["times"]["V0"],.35)
                    frame=nearest(video[p],at,.35)
                    if not ref or not frame:
                        continue
                    d=features.difference(ref,frame)
                    verdict=True if d<=study["limits"]["match_threshold"] else False if d>=study["limits"]["mismatch_threshold"] else None
                    mapped(p,at,anchor,"picture_match",verdict,"boolean","dhash_v1",
                               status="unknown" if verdict is None else "valid",pts=frame["pts"],base=frame["time_base"])
            context["reviewer_id"]=review.get("reviewer_id")
            context["sha256"]=digest_after_flush(writer)
            write(root/"context.json",context)
            write(root/"alignment.json",anchors)
            write(root/"media_quality.json",study["quality"])
            writer.seal()
        finally:
            writer.handle.close()
        root.rename(output)
    return writer.n


def digest_after_flush(writer):
    writer.handle.flush()
    return digest(writer.path)


def nearest(rows,t,limit):
    i=features.bisect_left(rows,t,key=lambda r:r["t"])
    r=min(rows[max(0,i-1):i+1],key=lambda r:abs(r["t"]-t))
    return r if abs(r["t"]-t)<=limit else None


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("output",type=Path)
    p.add_argument("config",type=Path)
    p.add_argument("--agent-a",action="append",type=Path,default=[])
    p.add_argument("--agent-b",action="append",type=Path,default=[])
    p.add_argument("--review",type=Path)
    a=p.parse_args()
    print(assemble(a.output,json.loads(a.config.read_bytes()),a.agent_a,a.agent_b,
                   json.loads(a.review.read_bytes()) if a.review else None))
