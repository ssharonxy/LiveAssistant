import unittest

from check_replay import equivalent


class ReplayComparison(unittest.TestCase):
    def setUp(self):
        self.scores = dict(A01=.018, A02=.882, A03=.098, A04=.002)
        self.report = dict(actual_method="e1_pyrca", model_executed=True, scores=self.scores,
                           causes=["A02"], refs=["b1"], query_count=3, elapsed_ms=11)
        self.roundoff = dict(self.scores, A01=.018000000000000002)

    def test_model_roundoff_only(self):
        self.assertTrue(equivalent(self.report, dict(self.report, scores=self.roundoff, elapsed_ms=9)))
        for diff in (dict(scores=dict(self.scores, A02=.88200001)), dict(scores={}),
                     dict(causes=["A03"]), dict(refs=["b2"]), dict(query_count=2),
                     dict(fallback="model_timeout"), dict(model_executed=False)):
            with self.subTest(diff=diff):
                self.assertFalse(equivalent(self.report, dict(self.report, **diff)))

    def test_other_methods_remain_exact(self):
        for change in (dict(actual_method="e1_bayes"), dict(model_executed=False),
                       dict(fallback="model_unavailable")):
            left = dict(self.report, **change)
            self.assertFalse(equivalent(left, dict(left, scores=self.roundoff)))
