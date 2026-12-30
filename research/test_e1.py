"""Deterministic tests. No device access, sockets, PyRCA or field labels needed."""
from itertools import product
from pathlib import Path
from tempfile import TemporaryDirectory
import json
import sqlite3
import subprocess
import unittest
from unittest.mock import patch

import assessment
import benchmark
import demo
import e1
import e1_score
import evaluate
import evidence
import pyrca_adapter
from prepare import write


class Controlled(unittest.TestCase):
    def setUp(self):
        tmp=TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root=Path(tmp.name)
        self.db=self.root/"mock.db"
        self.row=dict(session_id="S001",trial_id="T001",scene="speech",material_id="M1",split="development")

    def create(self,code="A02"):
        self.label=demo.trial(self.root/"archive",self.row,code)
        evidence.ingest(self.db,self.root/"archive")
        self.con=benchmark.connect(self.db)
        self.addCleanup(self.con.close)
        self.trial=dict(self.con.execute("SELECT * FROM trials").fetchone())

    def report(self,method="e1_bayes",variant="clean",**kw):
        return assessment.assess(self.con,self.trial,dict(start_s=30,end_s=40,method=method,**kw),variant=variant)

    def test_signature_space(self):
        for states in product((False,True,None),repeat=3):
            values=dict(zip(e1.AUX,states))
            scores=e1.posterior(values)
            self.assertAlmostEqual(sum(scores),1)
            strict=e1.infer("e1_strict",values)
            result=e1.infer("e1_bayes",values)
            if all(v is None for v in states):
                self.assertEqual(result["abstention"],"no_auxiliary_evidence")
            if not e1.compatible(values):
                self.assertEqual(result["abstention"],"conflict")
                self.assertEqual(strict["abstention"],"conflict")
            if result["abstention"] is None:
                self.assertEqual(len(result["causes"]),1)
                self.assertGreater(max(scores),.8)
                self.assertIn(result["causes"][0],strict["causes"])

    def test_a01_no_invented_boundary(self):
        self.create("A01")
        r=self.report()
        self.assertEqual(r["causes"],["A01"])
        self.assertIsNone(r["bounds"])
        self.assertEqual(e1_score.cohort({"T001":self.trial},{"T001":self.label}),{"T001":"A01"})
        for code in ("A02",None):
            with self.assertRaises(ValueError):
                e1_score.cohort({"T001":self.trial},{"T001":dict(self.label,root_cause=code)})

    def test_a05_out_of_scope(self):
        self.create("A05")
        r=self.report()
        self.assertEqual((r["status"],r["query_count"],r["causes"]),("outside_scope",0,[]))

    def test_normal(self):
        self.create("N02")
        with patch.object(pyrca_adapter,"predict",side_effect=AssertionError):
            r=self.report("e1_pyrca")
            self.assertEqual((r["status"],r["query_count"]),("normal",0))

    def test_policy_budget_and_visibility(self):
        self.create()
        for method in e1.TWO:
            r=self.report(method)
            log=r["query_log"]
            self.assertEqual(len({q["point"] for q in log}),2)
            self.assertEqual(sum(q["cost"] for q in log),2)
            self.assertTrue(set(r["unqueried"]).isdisjoint(r["observations"]))
            self.assertEqual(len(r["event_refs"]),5)
        r=self.report("e1_branch",variant="lost_A2")
        self.assertEqual([(q["point"],q["result"]) for q in r["query_log"]],[("A2","unavailable"),("A1","ok")])
        self.assertEqual(self.report(hide="A2")["query_count"],2)
        self.assertEqual(self.report(hide="A2")["causes"],["A02","A03"])
        self.assertEqual(self.report(variant="conflict")["status"],"conflict")
        self.assertEqual(self.report(variant="group_loss")["abstention"],"no_auxiliary_evidence")
        self.assertEqual(self.report(variant="flip_A2")["causes"],["A03"])
        self.assertEqual(self.report()["causes"],["A02"])
        self.assertEqual(self.report(hide="P3")["query_count"],0)

    def test_invalid_options(self):
        self.create()
        for kw in [dict(kind="E3"),dict(budget=1),dict(budget=3.5),dict(ablation="no_route"),
                   dict(method="e1_branch",budget=3),dict(variant="other")]:
            with self.assertRaises(ValueError):
                self.report(**kw)
        with self.assertRaises(ValueError):
            evidence.query(self.con,"/api/v1/trials/T001/assessment?method=e1_bayes&start_s=30&end_s=40&variant=flip_A2")

    def test_pyrca_boundary(self):
        self.create("A03")
        with patch.object(pyrca_adapter,"predict",return_value=(.01,.03,.94,.02)) as model:
            r=self.report("e1_pyrca",hide="A2")
            model.assert_called_once_with({"A1":0,"A3":1})
            self.assertEqual(r["scores"]["A03"],.94)
        for failure,reason in [(TimeoutError,"model_timeout"),(RuntimeError,"model_unavailable")]:
            with patch.object(pyrca_adapter,"predict",side_effect=failure):
                r=self.report("e1_pyrca")
                self.assertEqual((r["fallback"],r["actual_method"],r["scores"]),(reason,"e1_strict",{}))
        with patch("subprocess.run",side_effect=subprocess.TimeoutExpired("pyrca",1)):
            with self.assertRaises(TimeoutError):
                pyrca_adapter._run((("A1",0),))

    def test_http_parity(self):
        self.create()
        for m in e1.METHODS:
            r=self.report(m)
            _,http=evidence.query(self.con,"/api/v1/trials/T001/assessment?start_s=30&end_s=40&method="+m)
            for key in ("method","scores","causes","refs","bounds","query_count","context_sha256"):
                self.assertEqual(r[key],http[key])

    def test_missing_content_time_is_not_aligned(self):
        self.create()
        with sqlite3.connect(self.db) as c:
            c.execute("DELETE FROM content_times WHERE id IN (SELECT id FROM evidence WHERE point='A2')")
        self.assertIn("A2",self.report()["missing"])

    def test_controlled_freeze_and_score(self):
        self.create()
        row2=dict(self.row,trial_id="T002")
        label2=demo.trial(self.root/"archive2",row2,"A03")
        evidence.ingest(self.db,self.root/"archive2")
        private=self.root/"truth_private"
        private.mkdir()
        truth=private/"labels.jsonl"
        truth.write_text(json.dumps(self.label)+"\n"+json.dumps(label2))
        schedule=self.root/"schedule.json"
        write(schedule,[self.row,row2])
        spec=self.root/"frozen.json"
        results=self.root/"results"
        benchmark.freeze(self.db,schedule,spec,split="development",controlled=True)
        benchmark.run(self.db,spec,results)
        info=evaluate.evaluate(results,truth,self.root/"report")
        self.assertEqual(info["original_events"],2)
        self.assertIn(info["fixed"],e1.PAIRS)
        self.assertIsNone(e1_score.risk([],1)[2])
        with (results/"runs.jsonl").open("a") as f:
            f.write("{}\n")
        with self.assertRaises(ValueError):
            evaluate.evaluate(results,truth,self.root/"again")
