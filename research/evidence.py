"""Offline trial index. Only the import command opens a writable connection."""
import argparse
import hashlib
import json
import math
import re
import sqlite3
from contextlib import closing
from datetime import datetime, timezone

import assessment
from prepare import digest
from study import validate, finite
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

POINTS = "A1 A2 A3 P1 P2 P3 V0 V1 V2 D1 N1".split()
FIELDS = set("""schema_version evidence_id session_id trial_id collector_id point_id source_id
host_utc mono_ns media_pts time_base trial_offset_s metric value unit validity program_state
measurement_method clock_error_ms file_path reason""".split())


def require(ok):
    if not ok:
        raise ValueError("Invalid trial or evidence")


def number(v):
    return type(v) in (int, float) and math.isfinite(v) and v >= 0


def ingest(db, root):
    manifest = root / "manifest.json"
    source = root / "evidence.jsonl"
    require(not manifest.is_symlink() and not source.is_symlink())
    m = json.loads(manifest.read_bytes())
    raw = source.read_bytes()
    require(set(m) == {"session_id", "trial_id", "mode", "sha256"})
    require(m["mode"] in ("MOCK", "REPLAY") and hashlib.sha256(raw).hexdigest() == m["sha256"])
    sid, tid = m["session_id"], m["trial_id"]
    require(re.fullmatch("S[0-9]+", sid) and re.fullmatch("T[0-9]+", tid))
    study_path = root / "study.json"
    info, times = None, {}
    require(m["mode"]!="REPLAY" or study_path.exists())
    if study_path.exists():
        require(not study_path.is_symlink())
        checks = root/"checksums.json"
        require(checks.is_file() and not checks.is_symlink())
        sums = json.loads(checks.read_bytes())
        require({"manifest.json","evidence.jsonl","study.json"} <= sums.keys())
        for name, expected in sums.items():
            path = root/name
            require(path.is_file() and not path.is_symlink() and path.resolve().is_relative_to(root.resolve()))
            require(digest(path)==expected)
        info = json.loads(study_path.read_bytes())
        validate(info)
        require(info["sha256"]==m["sha256"])
        for clip in info["clips"]:
            require(sums.get("previews/"+clip["id"]+".mp4")==clip["id"])
        if m["mode"]=="REPLAY":
            require(info["split"]!="demo" and info["basis"]!="mock_assumption" and
                    all(q["status"]!="test_pattern" for q in info["quality"].values()) and info.get("authorized_until")
                    and datetime.fromisoformat(info["authorized_until"])>datetime.now(timezone.utc))
        times = info.pop("content_times")
    rows = []
    for i, line in enumerate(raw.splitlines(), 1):
        e = json.loads(line)
        require(set(e) == FIELDS and e["schema_version"] == "1.0")
        if m["mode"]=="REPLAY":
            require(not e["measurement_method"].startswith("mock"))
        require(e["trial_id"] == tid and e["session_id"] == sid)
        require(e["point_id"] in POINTS and e["file_path"] == f"evidence.jsonl#L{i}")
        for k in "collector_id evidence_id source_id metric unit measurement_method".split():
            require(re.fullmatch(r"[a-zA-Z0-9_.%-]+", e[k]))
        require(e["host_utc"].endswith("Z") and datetime.fromisoformat(e["host_utc"][:-1]).tzinfo is None)
        require(type(e["mono_ns"]) is int and e["mono_ns"] >= 0)
        require(number(e["trial_offset_s"]) and number(e["clock_error_ms"]))
        require((e["media_pts"] is None and e["time_base"] is None) or
                (type(e["media_pts"]) is int and re.fullmatch("[1-9][0-9]*/[1-9][0-9]*", e["time_base"])))
        require(e["program_state"] in ("normal", "abnormal", "unknown"))
        if e["validity"] == "valid":
            require(type(e["value"]) in (bool, int, float) and math.isfinite(e["value"]) and e["reason"] is None)
        else:
            require(e["validity"] in ("unavailable", "stale", "unknown", "invalid"))
            require(e["value"] is None and e["program_state"] == "unknown" and
                    e["reason"] in ("no_source", "expired", "capture_error", "unverified"))
        rows.append((tid, e["evidence_id"], e["trial_offset_s"], e["point_id"], e["metric"], line.decode()))
    require(rows)
    require(times.keys() <= {r[1] for r in rows} and all(finite(t) for t in times.values()))
    with closing(sqlite3.connect(db)) as con, con:
        con.execute("CREATE TABLE IF NOT EXISTS trials(trial_id TEXT PRIMARY KEY, session_id, mode, sha256)")
        con.execute("CREATE TABLE IF NOT EXISTS evidence(tid,id,t REAL,point,metric,body,PRIMARY KEY(tid,id))")
        con.execute("CREATE INDEX IF NOT EXISTS timeline ON evidence(tid,t,id)")
        con.execute("CREATE TABLE IF NOT EXISTS studies(tid TEXT PRIMARY KEY, body TEXT)")
        con.execute("CREATE TABLE IF NOT EXISTS content_times(tid,id,t REAL,PRIMARY KEY(tid,id))")
        con.execute("CREATE INDEX IF NOT EXISTS point_time ON evidence(tid,point,t)")
        con.execute("BEGIN IMMEDIATE")
        require(not con.execute("SELECT 1 FROM trials WHERE mode<>? LIMIT 1",(m["mode"],)).fetchone())
        encoded = json.dumps(info,sort_keys=True) if info else None
        old = con.execute("SELECT * FROM trials WHERE trial_id=?", (tid,)).fetchone()
        key = (tid, sid, m["mode"], m["sha256"])
        if old:
            require(old == key)
            previous=con.execute("SELECT body FROM studies WHERE tid=?",(tid,)).fetchone()
            require((previous[0] if previous else None)==encoded)
            require(dict(con.execute("SELECT id,t FROM content_times WHERE tid=?",(tid,)))==times)
            return "unchanged"
        con.execute("INSERT INTO trials VALUES(?,?,?,?)", key)
        con.executemany("INSERT INTO evidence VALUES(?,?,?,?,?,?)", rows)
        if info:
            con.execute("INSERT INTO studies VALUES(?,?)",(tid,encoded))
            con.executemany("INSERT INTO content_times VALUES(?,?,?)",((tid,k,v) for k,v in times.items()))
        return f'{m["mode"]} {tid}: {len(rows)}'


def query(con, url):
    u = urlsplit(url)
    match = re.fullmatch(r"/api/v1/trials(?:/(T[0-9]+)(/evidence|/timeline|/assessment|/alignments)?)?", u.path)
    if not match:
        return 404, {"error": "not_found"}
    tid, route = match.groups()
    q = parse_qs(u.query, strict_parsing=True, keep_blank_values=True)
    require(all(len(v) == 1 for v in q.values()))
    params = {k:v[0] for k,v in q.items()}
    if route in ("/assessment","/alignments"):
        row=con.execute("SELECT * FROM trials WHERE trial_id=?",(tid,)).fetchone()
        if not row:
            return 404, {"error":"not_found"}
        if route=="/assessment":
            require("start_s" in params and "end_s" in params)
            return 200, assessment.assess(con,dict(row),params,assessment.planner_from_env())
        return 200, assessment.playback(con,dict(row),params)
    limit, offset = int(params.pop("limit", 100)), int(params.pop("cursor", 0))
    require(1 <= limit <= 500 and 0 <= offset <= 2**63-1)
    if tid:
        row = con.execute("SELECT * FROM trials WHERE trial_id=?", (tid,)).fetchone()
        if not row:
            return 404, {"error":"not_found"}
        result = dict(row)
        if result["mode"]=="REPLAY":
            assessment.load(con,result)
        if not route:
            require(not params)
            result["points"] = [dict(r) for r in con.execute(
                """SELECT point, json_extract(body,'$.validity') validity, count(*) samples,
                min(t) start_s,max(t) end_s FROM evidence WHERE tid=? GROUP BY point,validity""", (tid,))]
            return 200, result
        points = params.pop("points", ",".join(POINTS)).split(",")
        start, end = float(params.pop("start_s",0)), float(params.pop("end_s",1e300))
        require(number(start) and number(end) and start <= end and set(points) <= set(POINTS))
        aligned=route=="/timeline" and assessment.has_table(con,"content_times")
        axis="coalesce(c.t,e.t)" if aligned else "e.t"
        mapping="LEFT JOIN content_times c ON c.tid=e.tid AND c.id=e.id" if aligned else ""
        sql = f"""SELECT e.body,{('c.t' if aligned else 'NULL')} FROM evidence e {mapping}
                 WHERE e.tid=? AND {axis} BETWEEN ? AND ?
                 AND point IN (SELECT value FROM json_each(?))"""
        args = [tid,start,end,json.dumps(points)]
        if "evidence_id" in params:
            sql += " AND e.id=?"
            args.append(params.pop("evidence_id"))
        if "metric" in params:
            sql += " AND metric=?"
            args.append(params.pop("metric"))
        sql += f" ORDER BY {axis},e.id"
        result["time_axis"] = "content_s_or_trial_offset_s" if aligned else "trial_offset_s"
    else:
        result, args, sql = {}, [], "SELECT * FROM trials WHERE 1"
        if assessment.has_table(con,"studies"):
            sql += """ AND (mode!='REPLAY' OR EXISTS (SELECT 1 FROM studies WHERE tid=trial_id AND
                julianday(json_extract(body,'$.authorized_until'))>julianday('now')))"""
        else:
            sql += " AND mode!='REPLAY'"
        for k,col in (("mode","mode"), ("session","session_id")):
            if k in params:
                sql += f" AND {col}=?"
                args.append(params.pop(k))
        sql += " ORDER BY trial_id"
    require(not params)
    rows = con.execute(sql+" LIMIT ? OFFSET ?", args+[limit+1,offset]).fetchall()
    result["items"] = [json.loads(r[0]) if tid else dict(r) for r in rows[:limit]]
    if route=="/timeline":
        for item,row in zip(result["items"],rows):
            item["content_s"]=row[1]
    result["next_cursor"] = offset+limit if len(rows)>limit else None
    return 200, result


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        try:
            with closing(sqlite3.connect(self.server.db.resolve().as_uri()+"?mode=ro", uri=True)) as con:
                con.row_factory = sqlite3.Row
                con.execute("BEGIN")  # Pin one read snapshot across identity, grants and evidence.
                status, data = query(con, self.path)
        except PermissionError:
            status, data = 403, {"error":"expired"}
        except (ValueError, KeyError, TypeError, OverflowError):
            status, data = 400, {"error":"invalid_query"}
        except sqlite3.Error:
            status, data = 503, {"error":"index_unavailable"}
        body = json.dumps(data, indent=2).encode()
        self.send_response(status)
        self.send_header("Content-Type","application/json")
        self.send_header("Cache-Control","no-store")
        self.send_header("Content-Length",str(len(body)))
        self.end_headers()
        self.wfile.write(body)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("db", type=Path)
    parser.add_argument("--import-dir", type=Path)
    args = parser.parse_args()
    if args.import_dir:
        print(ingest(args.db, args.import_dir))
    else:
        with ThreadingHTTPServer(("127.0.0.1",17891), Handler) as server:
            server.db = args.db
            server.serve_forever()
