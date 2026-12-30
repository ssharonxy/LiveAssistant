"""Deterministic MOCK experiment. No physical injection and no field results."""
import argparse
import json
from pathlib import Path
import shutil
import subprocess

from evidence import ingest
from prepare import write, check
from protocol import plan
from study import metadata, Writer, AUDIO, VIDEO, MAIN

BOUNDARIES = {"A01":None,"A02":["A1","A2"],"A03":["A2","A3"],"A04":["A3","P1"],"A05":["P1","P2"],
              "V01":["V1","P1"],"V02":["P1","V2"],"V03":["V2","P2"],"L01":["P1","P2"],"L02":["P2","P3"]}


def trial(root, row, code, video=None):
    root.mkdir(parents=True)
    cfg=dict(row,mode="MOCK",stream_session_id="stream01",program_id="programme",target_id="out01",
             graph_rev="g1",threshold_rev="illustration",verified=True,timing_verified=True,
             duration_s=75,trial_start_utc="2026-01-01T00:00:00Z",collector_id="sim",
             clock_error_ms=10,expected_speech=[[0,30],[40,75]] if code=="N01" else [[0,75]])
    info=metadata(cfg)
    info["basis"]="mock_assumption"
    truth=BOUNDARIES.get(code)
    writer=Writer(root,cfg,info)
    for n in range(75):
        active=30<=n<40
        growth=min(7,max(0,n-15)*.16) if code in ("L01","L02") else 0
        p2=1+(growth if code=="L01" else 0)
        p3=(8 if code=="N02" else 3)+growth
        times={p:n for p in set(AUDIO+VIDEO)}
        times.update(P2=n+p2,P3=n+p3)
        info["anchors"].append(dict(content_s=n,times=times,confidence=1,segment=0,error_s=.02))
        for path,prefix,metric in [(AUDIO,"A","target_speech"),(VIDEO,"V","picture_match")]:
            for i,p in enumerate(path):
                if code.startswith(prefix) and active:
                    present=bool(truth and i<path.index(truth[1]))
                else:
                    present=not (metric=="target_speech" and code=="N01" and active)
                writer.add(p,times[p],metric,present,"boolean","mock_v1",content=n)
        for p in MAIN:
            writer.add(p,times[p],"arrival_s",times[p],"s","mock_v1",content=n)
        writer.add("N1",n,"backlog_bytes",round(growth*50000) if code=="L02" else 0,"bytes","mock_v1",content=n)
        writer.add("D1",n,"outputSkippedFrames",round(growth*5) if code=="L01" else 0,"frames","mock_v1",content=n)
    if video:
        # Silent technical test pattern only. Values above are scripted observations,
        # not inferred audio or an actual playout.
        from prepare import digest
        (root/"previews").mkdir()
        key=digest(video)
        shutil.copyfile(video,root/"previews"/(key+".mp4"))
        for p,offset in zip(MAIN,(0,1,3)):
            info["clips"].append(dict(id=key,point=p,start_s=offset,end_s=offset+75,video=True,audio=False))
            info["quality"][p]=dict(segments=1,gaps=[],status="test_pattern",video=True,audio=False)
    writer.seal()
    return dict(trial_id=row["trial_id"],session_id=row["session_id"],mode="MOCK",
                root_cause=code if code.startswith("A") else None,
                group={"A":"E1","V":"E2","L":"E3","N":"control"}[code[0]],verified=True,
                outcome="normal" if code.startswith("N") else "triggered",bounds=truth,
                identifiable=bool(truth),interval_s=[15,59] if code.startswith("L") else [30,40] if code[0]!="N" else None,
                slope=.16 if code.startswith("L") else None,reviewer="simulated")


def generate(dest,with_media=True):
    check(not dest.exists(),"choose new output")
    plan(dest/"public",dest/"truth_private",seed=811)
    trials=json.loads((dest/"truth_private/operators.json").read_bytes())["trials"]
    public=json.loads((dest/"public/schedule.json").read_bytes())
    pattern=None
    if with_media:
        pattern=dest/"pattern.mp4"
        subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","testsrc2=size=320x180:rate=8:duration=75",
                        "-an","-c:v","libx264","-preset","veryfast","-crf","32",str(pattern)],check=True)
    selected={}
    with (dest/"truth_private/labels.jsonl").open("x") as f:
        for row,op in zip(public,trials):
            if row["split"]=="pilot":
                continue
            tid=row["trial_id"]
            folder=dest/"archives"/tid
            video=pattern if op["condition"]=="A02" and row["split"]=="development" and not selected else None
            label=trial(folder,row,op["condition"],video)
            if video:
                selected["playback"]=tid
            f.write(json.dumps(label)+"\n")
            ingest(dest/"mock.db",folder)
    print("MOCK only. 72 simulated trials.",selected)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("output",type=Path)
    p.add_argument("--no-media",action="store_true")
    args=p.parse_args()
    generate(args.output,not args.no_media)
