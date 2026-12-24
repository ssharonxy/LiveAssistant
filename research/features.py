"""Offline features only. Source PTS and packet times remain in the sealed archive."""
from array import array
from bisect import bisect_left
import math
import re
from statistics import mean
import subprocess
import sys
import tempfile

from prepare import check


def ffmpeg(source, *args):
    return ["ffmpeg","-nostdin","-v","error","-protocol_whitelist","file","-i",str(source),*args]


def packets(source, path):
    with path.open("wb") as out:
        subprocess.run(["ffprobe","-v","error","-protocol_whitelist","file","-show_packets",
                        "-show_entries","packet=stream_index,pts,dts,pts_time,dts_time,size,duration_time,flags",
                        "-of","compact=p=0", str(source)], stdout=out, check=True, timeout=900)


def frames(source, stream, step=.5):
    # Sample existing frames, preserving display PTS instead of imposing a new FPS.
    filters = f"select=isnan(prev_selected_t)+gte(t-prev_selected_t\\,{step}),scale=9:8:flags=area,format=gray,showinfo"
    cmd = ["ffmpeg","-nostdin","-v","info","-copyts","-protocol_whitelist","file","-i",str(source),
           "-map","0:v:0","-vf",filters,"-fps_mode","passthrough","-f","rawvideo","pipe:1"]
    with tempfile.TemporaryFile() as log:
        raw = subprocess.run(cmd, stderr=log, stdout=subprocess.PIPE, check=True, timeout=900).stdout
        log.seek(0)
        pts = re.findall(rb"n:\s*\d+\s+pts:\s*(-?\d+)\s+pts_time:([^ ]+)",log.read())
    check(len(pts)*72 == len(raw) and pts, "missing video timestamps")
    previous = None
    result = []
    for i, (p, t) in enumerate(pts):
        pixels = raw[72*i:72*(i+1)]
        h = sum((pixels[j] > pixels[j+1]) << k for k, j in
                enumerate(j for j in range(72) if j % 9 != 8))
        result.append(dict(pts=int(p), pts_s=float(t), time_base=stream["time_base"],
                           dhash=f"{h:016x}", luminance=mean(pixels),
                           frame_delta=None if previous is None else mean(abs(x-y) for x,y in zip(pixels,previous))))
        previous = pixels
    return result


def vad_probabilities(source, channel, model):
    """Silero VAD v5/v6 ONNX at 16 kHz. No downloads or speaker inference."""
    import numpy as np
    import onnxruntime as ort
    engine=ort.InferenceSession(str(model),providers=["CPUExecutionProvider"])
    state=np.zeros((2,1,128),dtype=np.float32)
    context=np.zeros(64,dtype=np.float32)
    args=ffmpeg(source,"-map","0:a:0","-af",f"pan=mono|c0=c{channel}","-ar","16000","-f","f32le","pipe:1")
    scores=[]
    with subprocess.Popen(args,stdout=subprocess.PIPE) as proc:
        while block:=proc.stdout.read(512*4):
            chunk=np.frombuffer(block.ljust(512*4,b"\x00"),dtype="<f4")
            window=np.concatenate((context,chunk)).reshape(1,-1)
            out,state=engine.run(None,{"input":window,"state":state,"sr":np.array(16000,dtype=np.int64)})
            context=chunk[-64:]
            scores.append(float(out.reshape(-1)[0]))
        check(proc.wait()==0,"VAD decode failed")
    return scores


def audio_features(source, stream, vad=None):
    """Per-channel, one-second decoded windows with a 20 ms energy fingerprint."""
    rate, channels = int(stream["sample_rate"]), int(stream["channels"])
    check(0 < rate <= 384000 and 0 < channels <= 32, "unsupported audio format")
    args = ffmpeg(source,"-map","0:a:0","-f","f32le","-acodec","pcm_f32le","pipe:1")
    result = []
    with subprocess.Popen(args, stdout=subprocess.PIPE) as proc:
        while True:
            block = proc.stdout.read(rate * channels * 4)
            if not block:
                break
            pcm = array("f")
            pcm.frombytes(block)
            if sys.byteorder != "little":
                pcm.byteswap()
            levels = []
            for ch in range(channels):
                x = pcm[ch::channels]
                check(x, "truncated PCM")
                width = max(1,rate//50)
                def rms(samples):
                    return math.sqrt(sum(v*v for v in samples)/len(samples))
                energy = [round(20*math.log10(max(rms(x[j:j+width]),1e-9)),2)
                          for j in range(0,len(x),width)]
                levels.append(dict(channel=ch, valid_samples=len(x), rms=rms(x), peak=max(map(abs,x)),
                                   clip_ratio=sum(abs(v)>=.999 for v in x)/len(x), envelope=energy,
                                   active_fraction=sum(z > -48 for z in energy)/len(energy)))
            result.append(dict(offset_s=len(result), channels=levels))
        check(proc.wait()==0, "audio decode failed")
    if vad:
        for ch in range(channels):
            scores=vad_probabilities(source,ch,vad)
            for i,r in enumerate(result):
                parts=scores[math.ceil(i*16000/512):math.ceil((i+1)*16000/512)]
                if parts:
                    r["channels"][ch]["vad"]=mean(parts)
    return result


def preview(source, dest, has_video, has_audio):
    args = ["-map","0:v:0?","-map","0:a:0?","-map_metadata","-1","-map_chapters","-1"]
    if has_video:
        args += ["-vf","scale=w='min(iw,960)':h=-2,format=yuv420p","-c:v","libx264",
                 "-preset","veryfast","-crf","24","-fps_mode","passthrough"]
    if has_audio:
        args += ["-c:a","aac","-b:a","128k"]
    subprocess.run(ffmpeg(source,*args,"-movflags","+faststart",str(dest)),check=True,timeout=1800)


def difference(a,b):
    # Include mean luminance to distinguish flat black vs white frames.
    return (int(a["dhash"],16)^int(b["dhash"],16)).bit_count()/64 + abs(a["luminance"]-b["luminance"])/510


def correlate(a,b):
    if len(a)!=len(b) or len(a)<10:
        return None
    x,y = mean(a),mean(b)
    u,v = [i-x for i in a],[i-y for i in b]
    scale = math.sqrt(sum(i*i for i in u)*sum(i*i for i in v))
    return sum(i*j for i,j in zip(u,v))/scale if scale>1e-8 else None


def matches(reference, target, radius, audio=False):
    """Monotonic nearest unique matches. Repeated frames never create an anchor."""
    if not target:
        return {}
    times = [x["t"] for x in target]
    last = -1
    found = {}
    for a in reference:
        t = a["t"]
        candidates = []
        for j in range(bisect_left(times,t-radius),bisect_left(times,t+radius)):
            b = target[j]
            if audio:
                score = correlate(a["channels"][0]["envelope"],b["channels"][0]["envelope"])
                if score is None:
                    continue
                d = 1-score
            else:
                d = difference(a,b)
            candidates.append((d,j))
        candidates.sort()
        if not candidates:
            continue
        d,j = candidates[0]
        margin = min((v-d for v,k in candidates[1:] if abs(times[k]-times[j])>.65),default=1)
        if d > (.12 if audio else .10) or margin < .025 or j <= last:
            continue
        last = j
        found[t] = (times[j],1-d)
    return found


def align(video, audio, uncertainty, radius=30):
    """Reference the actual PGM. Conflicting modalities create a gap."""
    ref = video.get("P1") or audio.get("P1",[])
    rows = {a["t"]:dict(content_s=a["t"],times={"P1":a["t"]}, confidence=1.,
                        error_s=uncertainty+.5, basis="fingerprint", segment=0) for a in ref}
    for p in sorted((video.keys()|audio.keys())-{"P1"}):
        by_video = matches(video.get("P1",[]),video.get(p,[]),radius)
        by_audio = matches(audio.get("P1",[]),audio.get(p,[]),radius,True)
        last = -1
        audio_keys=sorted(by_audio)
        for t,r in rows.items():
            v=by_video.get(t)
            # Audio windows and frame PTS seldom have exactly equal starts.
            i=bisect_left(audio_keys,t)
            point=min(audio_keys[max(0,i-1):i+1],key=lambda k:abs(k-t),default=None)
            a=None
            if point is not None and abs(point-t)<.51:
                at,score=by_audio[point]
                a=(at,score)
            if v and a and abs(v[0]-a[0])>1:
                r.setdefault("conflicts",[]).append(p)
                continue
            pair = v or a
            if pair and pair[0]>last:
                last = r["times"][p] = pair[0]
                r["confidence"] = min(r["confidence"],pair[1])
                if not v:
                    r["error_s"] = max(r["error_s"],1+uncertainty)
    return list(rows.values())


def interpolate(anchors, point, t, max_gap=2):
    """Left/right anchors must be adjacent in the same segment."""
    i = bisect_left(anchors,t,key=lambda a:a["content_s"])
    if i<len(anchors) and anchors[i]["content_s"]==t:
        return anchors[i]["times"].get(point)
    if not 0<i<len(anchors):
        return None
    a,b=anchors[i-1:i+1]
    d=b["content_s"]-a["content_s"]
    if d>max_gap or a["segment"]!=b["segment"] or point not in a["times"] or point not in b["times"]:
        return None
    left,right=a["times"][point],b["times"][point]
    return left+(t-a["content_s"])*(right-left)/d if right>left else None
