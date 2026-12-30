"""Rebuild a synthetic event with the repository's original demo writer."""
import sys
from pathlib import Path
import os

from event_qc import forms, save, archive_summary, assess
sys.path.insert(0,str(Path(__file__).resolve().parents[1]))
import demo

ROW=dict(session_id="S901",trial_id="T9107",scene="speech",material_id="M901",split="development")


def build(base):
    base.mkdir(parents=True)
    record,hidden=base/"register",base/"private"
    record.mkdir()
    hidden.mkdir()
    root=base/"archive"
    demo.trial(root,ROW,"A02")
    event,truth=forms(ROW)
    event.update(acquisition="mock",fault_origin="synthetic",real_device=False,real_route=False,
                 graph_rev="g1",stream_session_id="stream01",material_group="G901",speaker_group="B901",
                 receipt_sha256=archive_summary(root)["receipt_sha256"])
    for q in event["points"].values():
        q.update(status="unavailable",reason="mock_no_recording")
    truth.update(planned="A02",root_cause="A02",impact="yes",symptom_content_s=[30,40],
                 stable_content_s=[32,37],protection="not_applicable",reason="scripted",
                 disposition="triggered")
    save(record/"T9107.json",event)
    save(hidden/"T9107.json",truth)
    save(base/"expected_qc.json",assess(event,truth,root))
    return event,truth,root


if __name__=="__main__":
    os.umask(0o077)
    build(Path(sys.argv[1]))
