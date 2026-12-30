import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

import event_qc as qc
from make_example import build, ROW
import protocol


class Audit(unittest.TestCase):
    def setUp(self):
        t=TemporaryDirectory()
        self.addCleanup(t.cleanup)
        self.base=Path(t.name)
        self.r,self.t,self.root=build(self.base/"sample")

    def test_mock_rejected(self):
        report=qc.assess(self.r,self.t,self.root)
        self.assertEqual(report,qc.load(Path(__file__).parent/"examples/expected_qc.json"))
        self.assertFalse(report["release_authorized"])
        self.r["acquisition"]="rehearsal"
        with self.assertRaisesRegex(ValueError,"origin mismatch"):
            qc.assess(self.r,self.t,self.root)

    def test_wrong_custody(self):
        self.r["receipt_sha256"]="a"*64
        with self.assertRaisesRegex(ValueError,"receipt"):
            qc.assess(self.r,self.t,self.root)
        self.t["trial_id"]="T000"
        with self.assertRaisesRegex(ValueError,"wrong event"):
            qc.assess(self.r,self.t,self.root)

    def test_tamper(self):
        with (self.root/"evidence.jsonl").open("a") as f:
            f.write("\n")
        with self.assertRaisesRegex(ValueError,"digest"):
            qc.archive_summary(self.root)

    def test_added_truth_file(self):
        qc.save(self.root/"label.json",self.t)
        with self.assertRaisesRegex(ValueError,"membership"):
            qc.archive_summary(self.root)

    def test_detect_known_label_even_after_reseal(self):
        p=self.root/"study.json"
        s=qc.load(p)
        s["root_cause"]="A02"
        p.unlink()
        qc.save(p,s)
        c=self.root/"checksums.json"
        obj=qc.load(c)
        obj[p.name]=qc.sha(p)
        c.unlink()
        qc.save(c,obj)
        with self.assertRaisesRegex(ValueError,"label in replay"):
            qc.archive_summary(self.root)

    def test_plan_and_separation(self):
        protocol.plan(self.base/"schedule", self.base/"key",seed=7)
        path=self.base/"schedule/schedule.json"
        with self.assertRaises(ValueError):
            qc.init(path,self.base/"r", self.base/"r/t")
        self.assertEqual(qc.init(path,self.base/"r",self.base/"t")["registered"],92)
        self.assertNotIn("planned",qc.load(self.base/"r/T1001.json"))
        with self.assertRaises(ValueError):
            qc.init(path,self.base/"r",self.base/"new")

    def test_lineage(self):
        d=self.base/"sample/register"
        self.assertEqual(qc.audit_split(d)["counts"],{"development":1})
        qc.save(d/"T9900.json",dict(self.r,session_id="S902",trial_id="T9900",split="blind",
                material_id="M902",material_group="G902"))
        with self.assertRaisesRegex(ValueError,"lineage_id"):
            qc.audit_split(d)

    def test_structural_checks_only(self):
        # Fabricated in memory to exercise branches. No real recordings.
        m,s,counts,tracks,h=qc.inspect_archive(self.root)
        m["mode"]="REPLAY"
        until="2099-01-01T00:00:00Z"
        s.update(authorized_until=until,basis="reviewed")
        self.r.update(acquisition="rehearsal",fault_origin="injected",real_device=True,real_route=True,
                      route_ref="R1",same_session_ref="SS",independent_playback_ref="PB",
                      speech_cue_ref="C",speaker_ref="S")
        self.r["rights"].update(grant_ref="GR",capture=True,research=True,expires_utc=until,withdrawal_ref="W")
        self.t.update(actual_action_ref="op0",attempt_s=29,effective_s=30,restored_s=40,
                      operator="o",reviewer="v",recovery_ref="r",cause_ref="b",symptom_ref="w",
                      adjudication="confirmed")
        for p in qc.MEDIA[:6]:
            self.r["points"][p].update(status="valid",reason=None,boundary=qc.BOUNDARY[p],
                  source_id=p,collector_id="M",recorder_group="rec",channel="ch1",quality_ref="q",
                  sync_ref="z",boundary_ref="y",offset_start_ms=-1,offset_end_ms=1,uncertainty_ms=2,drops=0)
            s["quality"][p]={"gaps":[]}
            tracks[p]=("M",dict(source_id=p,status="valid",verified=True,boundary=qc.BOUNDARY[p],
                    independent=True,same_session=True,segments=[dict(streams=[dict(codec_type="audio"),dict(codec_type="video")])]))
        with patch.object(qc,"inspect_archive",return_value=(m,s,counts,tracks,h)):
            test=lambda: qc.assess(self.r,self.t,self.root)["flags"]
            self.assertEqual(test(),[])
            tracks["A2"][1]["boundary"]="bus"
            tracks["P2"][1]["same_session"]=False
            self.t.update(reviewer="o",stable_content_s=[32,40],restored_s=29)
            self.r["rights"]["expires_utc"]="2020-01-01T00:00:00Z"
            self.assertTrue({"A2_boundary","P2_boundary","independent_review","stable_window","intervention","permission"}<=set(test()))
            self.r["acquisition"]="production"
            with self.assertRaisesRegex(ValueError,"outside rehearsal"):
                test()


if __name__=="__main__":
    unittest.main()
