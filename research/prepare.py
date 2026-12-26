"""Verify and merge sealed Agent A bundles without touching the evidence index."""
import argparse
import hashlib
import json
import re
import shutil
import tempfile
from datetime import datetime
from pathlib import Path

REASON = {"valid": None, "unknown": "unverified", "unavailable": "no_source",
          "invalid": "capture_error", "stale": "expired"}
IDENTITY = ("session_id", "trial_id", "mode", "graph_rev", "stream_session_id")
SNAPSHOTS = {"snapshot", "atem", "dm3s", "encoder"}


def check(ok, message):
    if not ok:
        raise ValueError(message)


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def write(path, data):
    path.write_text(json.dumps(data, sort_keys=True, allow_nan=False) + "\n", encoding="utf-8")


def verified_copy(source, dest):
    manifest = source / "checksums.json"
    check(not source.is_symlink() and not manifest.is_symlink(), "unsafe bundle")
    sums = json.loads(manifest.read_bytes())
    check({"context.json", "quality.json"} <= sums.keys(), "incomplete bundle")
    check({p.name for p in source.iterdir()} == set(sums) | {"checksums.json"}, "unsealed files")
    dest.mkdir()
    for name, expected in sums.items():
        check(re.fullmatch(r"(context|quality)\.json|(samples|heartbeat)-[0-9]{6,}\.jsonl", name),
              "unexpected file")
        file = source / name
        check(file.is_file() and not file.is_symlink(), "unsafe file")
        shutil.copyfile(file, dest / name)
        check(digest(dest / name) == expected, "checksum mismatch")
    write(dest / "checksums.json", sums)
    return json.loads((dest / "context.json").read_bytes()), json.loads((dest / "quality.json").read_bytes())


def prepare(sources, output):
    check(not output.exists(), "archive already exists")
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as temp:
        root = Path(temp) / "archive"
        raw = root / "raw"
        raw.mkdir(parents=True)
        bundles, context, quality = {}, {}, {}
        identity = None
        for source in sources:
            incoming = raw / ".incoming"
            cfg, q = verified_copy(source, incoming)
            key = tuple(cfg[k] for k in IDENTITY)
            collector = cfg["collector_id"]
            check(re.fullmatch("[A-Za-z0-9][A-Za-z0-9_.-]{0,63}", collector) and collector not in bundles,
                  "invalid or duplicate collector")
            check(cfg["mode"] in ("MOCK", "LIVE") and identity in (None, key), "mismatched trial")
            start = datetime.fromisoformat(cfg["trial_start_utc"])
            if identity is not None:
                check(start == origin, "multiple hosts require a common trial_start_utc")
            identity, origin = key, start
            check(q["final"]["collector_id"] == collector, "quality source mismatch")
            check(all((s["adapter"] == "mock") == (cfg["mode"] == "MOCK")
                      for s in q["final"]["sources"]), "mixed adapter modes")
            incoming.rename(raw / collector)
            bundles[collector] = (cfg, q)
            quality[collector] = q
        check(identity, "no collectors")
        session, trial, mode, graph, stream = identity
        count = 0
        evidence = root / "evidence.jsonl"
        with evidence.open("w", encoding="utf-8") as writer:
            for cid, (cfg, q) in sorted(bundles.items()):
                states = {s["source_id"]: s for s in q["final"]["sources"]}
                observed, totals = {}, dict.fromkeys(states, 0)
                for path in sorted((raw / cid).glob("samples-*.jsonl")):
                    with path.open(encoding="utf-8") as reader:
                        for line, text in enumerate(reader, 1):
                            row = json.loads(text)
                            check((row["session_id"], row["trial_id"], row["collector_id"]) ==
                                  (session, trial, cid), "foreign sample")
                            sid = row["source_id"]
                            s = states[sid]
                            totals[sid] += 1
                            check(row["point_id"] == s["point_id"], "point mismatch")
                            if s["point_id"] == "HOST":
                                continue
                            offset = row["trial_offset_s"]
                            # Repeated polls of one manual observation are not independent samples.
                            if s["adapter"] in SNAPSHOTS and row["validity"] == "valid":
                                if observed.get(sid) == row["observed_at"]:
                                    continue
                                observed[sid] = row["observed_at"]
                                offset = (datetime.fromisoformat(row["observed_at"]) - origin).total_seconds()
                                check(offset >= 0, "snapshot predates trial")
                            for metric, unit in sorted(s["units"].items()):
                                validity = row.get("missing", {}).get(metric, row["validity"])
                                value = row["values"].get(metric)
                                check((validity == "valid") == (value is not None), "invalid metric")
                                count += 1
                                eid = f"a{count:09d}"
                                data = dict(schema_version="1.0", session_id=session, trial_id=trial,
                                            collector_id=cid, source_id=sid, point_id=s["point_id"],
                                            evidence_id=eid, host_utc=row["host_utc"], mono_ns=row["mono_ns"],
                                            trial_offset_s=offset, clock_error_ms=cfg["clock_error_ms"],
                                            media_pts=None, time_base=None, metric=metric, unit=unit,
                                            measurement_method=s["adapter"]+"_v1", value=value,
                                            validity=validity, reason=REASON[validity], program_state="unknown",
                                            file_path=f"evidence.jsonl#L{count}")
                                writer.write(json.dumps(data, allow_nan=False) + "\n")
                                context[eid] = f"raw/{cid}/{path.name}#L{line}"
                check(all(totals[sid] == s["samples"] for sid, s in states.items()), "missing samples")
        check(count, "no evidence")
        sha = digest(evidence)
        write(root / "manifest.json", dict(session_id=session, trial_id=trial, sha256=sha,
              mode="MOCK" if mode == "MOCK" else "REPLAY"))
        write(root / "context.json", dict(graph_rev=graph, stream_session_id=stream,
              trial_start_utc=origin.isoformat(), sha256=sha, references=context,
              collectors={k: v[0] for k, v in bundles.items()}))
        write(root / "quality.json", quality)
        write(root / "checksums.json", {str(f.relative_to(root)): digest(f)
                                        for f in root.rglob("*") if f.is_file()})
        root.rename(output)
    return count


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    parser.add_argument("bundles", nargs="+", type=Path)
    args = parser.parse_args()
    print(prepare(args.bundles, args.output), "evidence records")
