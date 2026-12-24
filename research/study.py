"""Authoring contract shared by the offline import, replay and evaluation tools."""
from datetime import datetime, timedelta, timezone
import json
import math
import re

from prepare import check, digest, write

AUDIO = ["A1","A2","A3","P1","P2","P3"]
VIDEO = ["V0","V1","P1","V2","P2","P3"]
MAIN = ["P1","P2","P3"]
POINTS = set(AUDIO + VIDEO + ["D1","N1"])
DEFAULTS = dict(window_s=30, growth_s=3, slope=.07, coverage=.7, min_duration_s=2,
                max_gap_s=2, match_threshold=.15, mismatch_threshold=.30, baseline_noise_s=.3)
ID = re.compile(r"[a-zA-Z0-9][A-Za-z0-9_.-]{0,63}")
VERSION = "rca-1.0"


def finite(v):
    return type(v) in (float,int) and math.isfinite(v) and v>=0


def validate(study):
    allowed = {"version","program_id","target_id","graph_rev","stream_session_id","material_id",
               "paths","verified","basis","anchors","limits","clips","quality","scene","split",
               "start_utc","authorized_until","threshold_rev","content_times","sha256","expected_speech",
               "duration_s","timing_verified","alignment_rev"}
    check(study.keys() <= allowed and study["version"]==VERSION, "unsupported study")
    for k in ("program_id","target_id","graph_rev","stream_session_id","material_id","threshold_rev","alignment_rev"):
        check(ID.fullmatch(study[k]), "invalid identity")
    for k in ("verified","timing_verified"):
        check(type(study[k]) is bool, "verification required")
    check(study["split"] in ("pilot","development","blind","demo"), "unknown split")
    check(study["scene"] in ("speech","dialogue","slides","pilot","demo"), "unknown scene")
    check(study["basis"] in ("mock_assumption","reviewed","fingerprint","unverified"),"unknown alignment")
    check(finite(study["duration_s"]) and 0<study["duration_s"]<=86400, "invalid length")
    paths = study["paths"]
    for k, order in (("E1",AUDIO),("E2",VIDEO)):
        path = paths[k]
        check(path == [p for p in order if p in path] and all(p in path for p in MAIN), "ambiguous routing")
    limits = study["limits"]
    check(set(limits)==set(DEFAULTS) and all(finite(v) for v in limits.values()) and
          0<limits["coverage"]<=1 and limits["window_s"]>=3 and limits["max_gap_s"]>0 and
          limits["min_duration_s"]>0 and limits["match_threshold"] < limits["mismatch_threshold"],
          "invalid thresholds")
    last = {}
    for a in study["anchors"]:
        check(set(a)<= {"content_s","times","error_s","confidence","segment","basis","conflicts"}
              and a.get("basis","reviewed") in ("reviewed","fingerprint","mock_assumption")
              and set(a.get("conflicts",[]))<=POINTS and a["times"] and a["times"].keys()<=POINTS and finite(a["error_s"]) and
              finite(a["confidence"]) and .8<=a["confidence"]<=1 and type(a["segment"]) is int,
              "ambiguous anchor")
        for p,t in dict(a["times"], content=a["content_s"]).items():
            check(finite(t) and t>last.get(p,-1), "non-monotonic anchors")
            last[p]=t
    for clip in study["clips"]:
        check(set(clip)=={"id","point","start_s","end_s","audio","video"} and
              re.fullmatch("[0-9a-f]{64}",clip["id"]) and clip["point"] in POINTS and
              finite(clip["start_s"]) and finite(clip["end_s"]) and clip["start_s"]<clip["end_s"],
              "invalid clip")
    last=0
    for a,b in study["expected_speech"]:
        check(finite(a) and finite(b) and last<=a<b<=study["duration_s"],"bad speech schedule")
        last=b
    check(study["quality"].keys()<=POINTS and set(paths)=={"E1","E2"},"unexpected point")
    for q in study["quality"].values():
        check(q.keys()<={"status","segments","audio","video","gaps","boundary","spans"} and
              q["status"] in ("valid","partial","unavailable","test_pattern"),"unexpected quality")


def metadata(cfg):
    data = {k:cfg[k] for k in ("program_id","target_id","graph_rev","stream_session_id",
            "material_id","scene","split","verified","timing_verified","duration_s","threshold_rev")}
    data.update(version=VERSION, paths=cfg.get("paths",{"E1":AUDIO,"E2":VIDEO}), quality={},
                basis="unverified", clips=[],anchors=[],limits=DEFAULTS | cfg.get("limits",{}),
                alignment_rev=cfg.get("alignment_rev","v1"),content_times={},
                expected_speech=cfg.get("expected_speech",[]),start_utc=cfg["trial_start_utc"],
                authorized_until=cfg.get("replay_until"))
    validate(data)
    return data


class Writer:
    def __init__(self, root, cfg, study):
        self.root, self.cfg, self.study = root, cfg, study
        self.path = root/"evidence.jsonl"
        self.n=0
        if self.path.exists():
            with self.path.open("rb") as f:
                self.n=sum(1 for _ in f)
        self.start = datetime.fromisoformat(study["start_utc"])
        check(self.start.tzinfo is not None,"UTC required")
        self.handle = self.path.open("a", encoding="utf8")

    def add(self, point, t, metric, value, unit, method, *, content=None, pts=None, base=None,
            source=None, collector=None, error_ms=None, status=None):
        self.n+=1
        eid = f"b{self.n:09d}"
        if content is not None:
            self.study["content_times"][eid]=content
        validity = status or ("unavailable" if value is None else "valid")
        row = dict(schema_version="1.0", evidence_id=eid, session_id=self.cfg["session_id"],
                   trial_id=self.cfg["trial_id"], collector_id=collector or self.cfg["collector_id"],
                   source_id=source or point, point_id=point, media_pts=pts,time_base=base, trial_offset_s=t,
                   host_utc=(self.start+timedelta(seconds=t)).astimezone(timezone.utc).isoformat().replace("+00:00","Z"),
                   mono_ns=round(t*1e9),metric=metric,unit=unit,measurement_method=method,value=value,
                   validity=validity,program_state="unknown", reason={"valid":None,"unavailable":"no_source",
                   "unknown":"unverified","invalid":"capture_error","stale":"expired"}[validity],
                   clock_error_ms=error_ms if error_ms is not None else self.cfg["clock_error_ms"],
                   file_path=f"evidence.jsonl#L{self.n}")
        self.handle.write(json.dumps(row,allow_nan=False,separators=(",",":"))+"\n")
        return eid

    def seal(self):
        self.handle.close()
        validate(self.study)
        sha = digest(self.path)
        self.study["sha256"]=sha
        write(self.root/"study.json",self.study)
        write(self.root/"manifest.json",dict(session_id=self.cfg["session_id"],trial_id=self.cfg["trial_id"],
              mode="MOCK" if self.cfg["mode"]=="MOCK" else "REPLAY",sha256=sha))
        write(self.root/"checksums.json",{str(p.relative_to(self.root)):digest(p)
              for p in self.root.rglob("*") if p.is_file() and p!=self.root/"checksums.json"})
