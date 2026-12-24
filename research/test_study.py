import json
from pathlib import Path
import sqlite3
from contextlib import closing
from tempfile import TemporaryDirectory
import unittest

import assessment
import assemble
import benchmark
import demo
import evaluate
import evidence
import features
import protocol
import rules
from prepare import write
from study import DEFAULTS


class Trial(unittest.TestCase):
    def setUp(self):
        tmp=TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root=Path(tmp.name)
        self.db=self.root/"mock.db"
        self.row=dict(session_id="S001",trial_id="T001",scene="speech",material_id="M1",split="blind")
        self.archive=self.root/"archive"
        self.schedule=self.root/"schedule.json"
        write(self.schedule,[self.row])

    def create(self,code):
        self.label=demo.trial(self.archive,self.row,code)
        evidence.ingest(self.db,self.archive)
        self.con=benchmark.connect(self.db)
        self.addCleanup(self.con.close)
        self.trial=dict(self.con.execute("SELECT * FROM trials").fetchone())

    def report(self,kind="E1",**kw):
        return assessment.assess(self.con,self.trial,dict(start_s=0,end_s=75,kind=kind,**kw))

    def test_planning(self):
        public,private=self.root/"public",self.root/"truth"
        with self.assertRaises(ValueError):
            protocol.plan(public,public/"truth")
        self.assertEqual(protocol.plan(public,private,seed=1),dict(pilot=20,formal=72))
        ops=json.loads((private/"operators.json").read_bytes())
        self.assertNotIn("condition",(public/"schedule.json").read_text())
        self.assertEqual(len({x["trial_id"] for x in ops["trials"]}),92)
        protocol.mark(private,"T1001","op","attempt",30)
        self.assertFalse(protocol.preflight(public/"inventory.json")["ready_for_review"])

    def test_e1_budget_and_masks(self):
        self.create("A02")
        r=self.report()
        self.assertEqual(r["bounds"],["A1","A2"])
        self.assertEqual(r["query_count"],2)
        self.assertEqual(self.report(hide="A2")["bounds"],["A1","A3"])
        self.assertIsNone(self.report(budget=0)["bounds"])
        self.assertEqual(self.report(method="B0")["initial_points"],["P3"])
        self.assertEqual(self.report(method="B1")["query_count"],0)
        self.assertEqual(self.report(method="agent")["fallback"],"model_unavailable")
        self.assertIsNone(self.report(hide="P3")["detected"])
        for bad in [dict(hide="X"),dict(budget=9),dict(method="unknown")]:
            with self.assertRaises(ValueError):
                self.report(**bad)

    def test_e2(self):
        self.create("V03")
        self.assertEqual(self.report("E2")["bounds"],["V2","P2"])
        self.assertIsNone(self.report("E2",hide="V0")["detected"])
        self.assertEqual(self.report("E2",hide="V2")["resolution"],"uncertain")

    def test_e3(self):
        self.create("L02")
        r=self.report("E3")
        self.assertEqual(r["bounds"],["P2","P3"])
        self.assertEqual(self.report("E3",hide="P2")["bounds"],["P1","P3"])
        self.assertEqual(self.report("E3",hide="P1")["status"],"not_measurable")
        self.assertIsNone(self.report("E3",ablation="no_alignment")["detected"])

    def test_controls(self):
        self.create("N01")
        for k in ("E1","E2","E3"):
            self.assertFalse(self.report(k)["detected"])
        for values in ({t:8 for t in range(75)},{t:1 if t<32 else 11 for t in range(75)}):
            self.assertFalse(rules.growth(values,DEFAULTS,.05)["detected"])

    def test_growth_cannot_bridge_a_segment_boundary(self):
        values={t:t*.17 for t in range(32)}
        self.assertTrue(rules.growth(values,DEFAULTS,.03)["detected"])
        self.assertIsNone(rules.growth(values,DEFAULTS,.03,{t:t//16 for t in values}))

    def test_conflict_and_query_constraints(self):
        self.create("A03")
        info=assessment.load(self.con,self.trial)
        seen=[]
        def get(p):
            seen.append(p)
            for t in range(30,40):
                yield dict(metric="target_speech",validity="valid",trial_offset_s=t,content_s=t,
                           value=p=="P2",clock_error_ms=5,evidence_id=f"{p}_{t}")
        r=rules.diagnose(info,get,"E1",30,40,"agent",1,["A2"],planner=lambda *a:"A2")
        self.assertNotIn("A2",seen)
        self.assertLessEqual(len(seen),4)
        self.assertEqual(r["status"],"conflict")
        self.assertTrue(r["contradicting_evidence_ids"])

    def test_assembly_gaps(self):
        q=dict(spans=[dict(start_s=0,end_s=1),dict(start_s=1.5,end_s=2)],gaps=[[1,1.5]])
        anchors=[dict(times={"P2":t},segment=0,content_s=t) for t in (.5,1.6)]
        info=dict(anchors=anchors,quality={"P2":q})
        assemble.check_anchors(info)
        self.assertIsNone(features.interpolate(anchors,"P2",1.2))
        anchors[0]["times"]["P2"]=1.2
        with self.assertRaises(ValueError):
            assemble.check_anchors(info)

    def test_flat_frames_are_ambiguous(self):
        frames=[dict(t=n,dhash="00",luminance=10) for n in range(10)]
        self.assertEqual(features.matches(frames,frames,30),{})
        self.assertIsNone(features.correlate([1]*30,[1]*30))

    def test_timeline_and_integrity(self):
        self.create("A02")
        self.assertEqual(evidence.ingest(self.db,self.archive),"unchanged")
        status,r=evidence.query(self.con,"/api/v1/trials/T001/timeline?points=P3&start_s=30&end_s=30")
        self.assertEqual(status,200)
        self.assertEqual(r["items"][0]["content_s"],30)
        self.assertEqual(r["items"][0]["trial_offset_s"],33)
        (self.archive/"study.json").write_text("{}")
        with self.assertRaises(ValueError):
            evidence.ingest(self.db,self.archive)

    def test_freeze_and_grade(self):
        self.create("A02")
        spec,results,private=self.root/"spec",self.root/"results",self.root/"private"
        private.mkdir()
        labels=private/"labels.jsonl"
        write(labels,self.label)
        benchmark.freeze(self.db,self.schedule,spec,methods=["adaptive","B1"])
        benchmark.run(self.db,spec,results)
        stats=evaluate.evaluate(results,labels,self.root/"report")
        self.assertEqual(stats["reviewed"],1)
        self.assertFalse(evaluate.score(self.label,self.report(method="B1"),"E1")["contains"])
        labels.write_text(labels.read_text()*2)
        with self.assertRaises(ValueError):
            evaluate.evaluate(results,labels,self.root/"duplicate")
        with closing(sqlite3.connect(self.db)) as c,c:
            c.execute("UPDATE content_times SET t=t+1")
        with self.assertRaises(ValueError):
            benchmark.run(self.db,spec,self.root/"changed")

    def test_no_leakage(self):
        self.create("N02")
        write(self.schedule,[self.row,dict(self.row,trial_id="T002",split="development")])
        with self.assertRaises(ValueError):
            benchmark.freeze(self.db,self.schedule,self.root/"spec")
        self.assertFalse(self.report("E3")["detected"])

    def test_existing_fixture(self):
        evidence.ingest(self.db,Path("fixture"))
        con=benchmark.connect(self.db)
        self.addCleanup(con.close)
        status,r=evidence.query(con,"/api/v1/trials/T001/assessment?start_s=30&end_s=40")
        self.assertEqual(status,200)
        self.assertEqual(r["bounds"],["A1","A2"])
        self.assertIn("P2",r["missing"])

    def test_real_review_requires_independent_observer(self):
        public,private=self.root/"public",self.root/"truth"
        protocol.plan(public,private,seed=1)
        op=json.loads((private/"operators.json").read_bytes())["trials"][0]
        tid=op["trial_id"]
        label=dict(mode="REPLAY",session_id=op["session_id"],trial_id=tid,operator="op1",reviewer="op1",
            group={"A":"E1","V":"E2","L":"E3"}[op["condition"][0]],outcome="triggered",
            references=["record1"],confidence="high",verified=True,identifiable=False,interval_s=[35,40],
            recovery_verified=True)
        file=private/"review.json"
        write(file,label)
        with self.assertRaises(ValueError):
            protocol.verify(private,file)
        write(file,dict(label,reviewer="second"))
        with self.assertRaises(ValueError):
            protocol.verify(private,file)
        for action,t in (("attempt",30),("effective",32),("restored",40)):
            protocol.mark(private,tid,"op1",action,t)
        self.assertTrue(protocol.verify(private,file)["recorded"])
        self.assertEqual(protocol.pilot_report(private)[op["condition"]]["verified"],1)
        with self.assertRaises(ValueError):
            protocol.verify(private,file)

    def test_replay_expiry_and_model(self):
        self.create("A02")
        result=assessment.assess(self.con,self.trial,dict(start_s=0,end_s=75,kind="E1",method="B3"),
                                 planner=lambda task,*args:"abstain")
        self.assertEqual(result["status"],"insufficient_evidence")
        self.assertIsNone(result["bounds"])
        with closing(sqlite3.connect(self.db)) as c,c:
            c.execute("UPDATE trials SET mode='REPLAY'")
            c.execute("""UPDATE studies SET body=json_set(body,'$.authorized_until','2000-01-01T00:00:00Z')""")
        self.assertEqual(evidence.query(self.con,"/api/v1/trials")[1]["items"],[])
        for suffix in ("","/evidence","/alignments","/assessment?start_s=0&end_s=5"):
            with self.assertRaises(PermissionError):
                evidence.query(self.con,"/api/v1/trials/T001"+suffix)

    def test_agent_b_round_trip(self):
        import os
        import subprocess
        command=os.environ.get("TEST_MEDIA_AGENT")
        if not command:
            self.skipTest("set TEST_MEDIA_AGENT to the compiled binary for FFmpeg integration")
        movie=self.root/"reference.mp4"
        subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","testsrc2=size=160x90:rate=10:duration=5",
                        "-an","-c:v","libx264",str(movie)],check=True)
        cfg=dict(self.row,mode="MOCK",stream_session_id="stream",graph_rev="g1",collector_id="media1",
             trial_start_utc="2026-01-01T00:00:00Z",clock_error_ms=10,output_dir=str(self.root/"raw"),
             sources=[dict(source_id="src"+p,adapter="file",file=str(movie),point_id=p,boundary=b,
                           verified=True,independent=True,same_session=True,offset_s=i)
                      for i,(p,b) in enumerate([("P1","pgm"),("P2","receiver"),("P3","playback"),("V0","reference")])])
        config=self.root/"record.json"
        media_cfg={k:v for k,v in cfg.items() if k not in ("split","material_id","scene")}
        write(config,media_cfg)
        subprocess.run([command,"-config",str(config)],check=True)
        bundle=self.root/"raw/MOCK/S001/T001/media1"
        cfg.update(program_id="test",target_id="host",verified=True,preview=True,timing_verified=True,
                   duration_s=5,threshold_rev="v1")
        assemble.assemble(self.archive,cfg,[],[bundle])
        evidence.ingest(self.db,self.archive)
        info=json.loads((self.archive/"study.json").read_bytes())
        self.assertEqual(len(info["clips"]),3)
        self.assertGreater(len(info["anchors"]),1)
        self.assertEqual(evidence.ingest(self.db,self.archive),"unchanged")
        with self.assertRaises(ValueError):
            assemble.assemble(self.root/"other",cfg,[],[bundle],{"reviewer_id":"r","condition":"A01"})
        (bundle/"P1/000000.mp4").write_bytes(b"tampered")
        with self.assertRaises(ValueError):
            assemble.assemble(self.root/"bad",cfg,[],[bundle])
