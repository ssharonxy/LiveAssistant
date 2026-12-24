import json
import sqlite3
from contextlib import closing
from pathlib import Path
import tempfile
import unittest

import evidence
from prepare import prepare, digest, write


class TestPrepare(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.archive = self.root / "archive"

    def bundle(self, name, graph="g1", mode="MOCK"):
        root = self.root / name
        root.mkdir()
        stamp = "2026-01-01T00:00:00Z"
        ids = dict(session_id="S001", trial_id="T101", collector_id=name)
        write(root / "context.json", dict(**ids, graph_rev=graph, stream_session_id="stream01",
              trial_start_utc=stamp, mode=mode, clock_error_ms=10))
        state = dict(source_id="n1", point_id="N1", samples=1, adapter="mock",
                     units={"tx_bytes": "bytes", "tx_bps": "bps", "up": "boolean"})
        write(root / "quality.json", {"final": {**ids, "sources": [state]}})
        write(root / "samples-000000.jsonl", dict(**ids, source_id="n1", point_id="N1",
              values={"up": False, "tx_bytes": 0}, validity="valid", missing={"tx_bps": "unknown"},
              observed_at=stamp, host_utc=stamp, mono_ns=0, trial_offset_s=0))
        write(root / "checksums.json", {f.name: digest(f) for f in root.iterdir()})
        return root

    def test_merge_reimport_rebuild(self):
        first, second = self.bundle("mac01"), self.bundle("gateway01")
        self.assertEqual(prepare([first, second], self.archive), 6)
        other = self.root / "second"
        prepare([second, first], other)
        self.assertEqual(digest(self.archive / "evidence.jsonl"), digest(other / "evidence.jsonl"))
        for db in [self.root / "index.db", self.root / "rebuild.db"]:
            self.assertEqual(evidence.ingest(db, self.archive), "MOCK T101: 6")
            self.assertEqual(evidence.ingest(db, other), "unchanged")
        with closing(sqlite3.connect(db)) as con:
            con.row_factory = sqlite3.Row
            status, data = evidence.query(con, "/api/v1/trials/T101/evidence?points=N1")
            self.assertEqual(status, 200)
            self.assertEqual([r["value"] for r in data["items"]], [None, 0, False] * 2)
            self.assertIs(data["items"][2]["value"], False)
            self.assertEqual(data["items"][0]["reason"], "unverified")

    def test_tamper_and_partial(self):
        bundle = self.bundle("one")
        path = bundle / "samples-000000.jsonl"
        path.write_bytes(path.read_bytes() + b" ")
        with self.assertRaisesRegex(ValueError, "checksum"):
            prepare([bundle], self.archive)
        self.assertFalse(self.archive.exists())
        (bundle / "samples-000001.jsonl.partial").touch()
        with self.assertRaisesRegex(ValueError, "unsealed"):
            prepare([bundle], self.archive)

    def test_no_cross_trial_merges(self):
        a = self.bundle("one")
        for b in [self.bundle("two", graph="g2"), self.bundle("three", mode="LIVE"), a]:
            with self.assertRaises(ValueError):
                prepare([a, b], self.archive)
        self.assertFalse(self.archive.exists())
