import csv
from pathlib import Path
import unittest
from tempfile import TemporaryDirectory
from agreement import summarize


class Pairing(unittest.TestCase):
    def run_rows(self,labels):
        with TemporaryDirectory() as t:
            path=Path(t)/"r.tsv"
            with path.open("w") as f:
                header=(Path(__file__).parent/"templates/observations.tsv").read_text()
                f.write(header)
                w=csv.writer(f,delimiter="\t")
                for step,pair in enumerate(labels):
                    for who,value in pair:
                        w.writerow(["T9107",step,step+1,"A2","target_speech",who,1,value,"high","EV",1,0,""])
            return summarize(path)[0]

    def test_three_states(self):
        r=self.run_rows([[("B","present"),("A","present")],[("A","unknown"),("B","absent")],[("A","absent")]])
        self.assertEqual(r["events"],1)
        self.assertEqual(len(r["unpaired"]),1)
        self.assertAlmostEqual(r["results"][0]["kappa"],1/3)
        self.assertEqual(r["results"][0]["agreement"],.5)

    def test_constant(self):
        r=self.run_rows([[("B","present"),("A","present")]])
        self.assertIsNone(r["results"][0]["kappa"])

    def test_duplicate(self):
        with self.assertRaises(ValueError):
            self.run_rows([[("A","present"),("A","absent")]])
