"""Protocol tests using only temporary simulations and synthetic arrival times."""
from pathlib import Path
from tempfile import TemporaryDirectory
import json
import unittest

import assessment
import benchmark
import demo
import evaluate
import evidence
import pilot
from prepare import write


class Pilot(unittest.TestCase):
    def setUp(self):
        tmp=TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root=Path(tmp.name)
        self.db=self.root/"pilot.db"
        self.schedule=[]
        self.labels=[]
        for i,code in enumerate(("V01","V02","V03","L01","L02","N02")):
            row=dict(trial_id=f"T{i}",session_id="S001",split="blind",scene="speech",material_id="M1")
            self.schedule.append(row)
            folder=self.root/row["trial_id"]
            self.labels.append(demo.trial(folder,row,code))
            evidence.ingest(self.db,folder)
        self.con=benchmark.connect(self.db)
        self.addCleanup(self.con.close)

    def run_case(self,n,method="e2_intent",**options):
        trial=dict(self.con.execute("SELECT * FROM trials WHERE trial_id=?",(f"T{n}",)).fetchone())
        params=dict(start_s=0,end_s=75,kind=pilot.METHODS[method][0],method=method)
        return assessment.assess(self.con,trial,params|options)

    def test_intent_and_one_distinct_query(self):
        for n,code in enumerate(("V01","V02","V03")):
            report=self.run_case(n)
            self.assertTrue(report["intent_verified"])
            self.assertEqual(report["source_candidates"],[code])
            self.assertEqual(report["bounds"],self.labels[n]["bounds"])
            self.assertEqual([q["point"] for q in report["query_log"]],["V1" if n==0 else "V2"])

    def test_loss_separate_from_mask_and_intent(self):
        result=self.run_case(2,hide="V0")
        self.assertIsNone(result["detected"])
        self.assertEqual(result["status"],"intent_unknown")
        self.assertEqual(result["query_count"],0)
        self.assertNotIn("V0",result["observations"])
        result=self.run_case(2,hide="V2")
        self.assertEqual(result["source_candidates"],["V02","V03"])
        self.assertEqual(result["query_count"],0)
        import sqlite3
        with sqlite3.connect(self.db) as writer:
            writer.execute("DELETE FROM evidence WHERE tid='T2' AND point='V2'")
        lost=self.run_case(2)
        self.assertEqual(lost["source_candidates"],["V02","V03"])
        self.assertEqual(lost["query_count"],1)
        self.assertEqual(lost["query_log"][0]["result"],"unavailable")

    def test_delay_same_window_and_budgets(self):
        for n in (3,4):
            for budget in (1,2):
                result=self.run_case(n,"e3_window_"+str(budget))
                self.assertEqual(result["bounds"],self.labels[n]["bounds"])
                log=result["query_log"]
                self.assertEqual(len({q["point"] for q in log}),budget)
                self.assertEqual(log[0]["point"],"D1" if n==3 else "N1")
                self.assertEqual(len({v["trend"]["start_s"] for v in result["delays"].values()}),1)
        self.assertEqual(self.run_case(3,"e3_window_2",hide="P2")["bounds"],["P1","P3"])
        self.assertEqual(self.run_case(5,"e3_window_1")["status"],"normal")
        self.assertEqual(self.run_case(3,"e3_window_1",end_s=29)["status"],"not_measurable")

    def test_protocol_rejection(self):
        for options in (dict(budget=2),dict(kind="E1"),dict(ablation="no_alignment")):
            with self.assertRaises(ValueError):
                self.run_case(0,**options)

    def test_freeze_and_independent_grading(self):
        write(self.root/"schedule.json",self.schedule)
        private=self.root/"private"
        private.mkdir()
        labels=private/"labels.jsonl"
        labels.write_text("".join(json.dumps(x)+"\n" for x in self.labels))
        spec=self.root/"frozen.json"
        benchmark.freeze(self.db,self.root/"schedule.json",spec,methods=list(pilot.METHODS),masks=["all","no_P2"])
        benchmark.run(self.db,spec,self.root/"results")
        info=evaluate.evaluate(self.root/"results",labels,self.root/"report")
        self.assertEqual(info["unscored_runs"],[])
        self.assertEqual(len((self.root/"results/runs.jsonl").read_text().splitlines()),36)


class Trend(unittest.TestCase):
    def test_plateau_step_and_segment_boundary(self):
        step={i:(3 if i<15 else 9,.01,0) for i in range(30)}
        self.assertFalse(pilot._window(step,0,0,.3)["detected"])
        split={i:(i*.16,.01,int(i>=15)) for i in range(30)}
        self.assertIsNone(pilot._window(split,0,0,.3))

    def test_missing_coverage(self):
        bins={i:(i*.16,.01,0) for i in range(30) if i%5}
        self.assertTrue(pilot._window(bins,0,0,.3)["detected"])
        del bins[1]
        self.assertIsNone(pilot._window(bins,0,0,.3))
