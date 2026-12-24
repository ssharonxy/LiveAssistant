import tempfile
from io import BytesIO
from types import SimpleNamespace
import unittest
from shutil import copytree
import evidence as ev


class TestIndex(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = copytree('fixture',ev.Path(temp.name)/'trial')
        self.db = self.root.parent/'index.db'
        self.assertEqual(ev.ingest(self.db,self.root),'MOCK T001: 18')

    def test_import(self):
        self.assertEqual(ev.ingest(self.db,self.root),'unchanged')
        p = self.root/'evidence.jsonl'
        p.write_bytes(p.read_bytes()+b' ')
        with self.assertRaises(ValueError):
            ev.ingest(self.db,self.root)

    def request(self, path, method="GET"):
        # Exercise the HTTP parser and handler without binding a port.
        raw = f"{method} /api/v1/{path} HTTP/1.0\r\n\r\n".encode()
        output = BytesIO()
        client = SimpleNamespace(makefile=lambda *args: BytesIO(raw), sendall=output.write)
        ev.Handler(client, ("127.0.0.1", 0), SimpleNamespace(db=self.db))
        headers, body = output.getvalue().split(b"\r\n\r\n", 1)
        status = int(headers.split()[1])
        return status, ev.json.loads(body) if status == 200 else None

    def test_http(self):
        self.assertEqual(self.request("trials")[1]["items"][0]["mode"], "MOCK")
        self.assertEqual(len(self.request("trials/T001")[1]["points"]), 6)
        data = self.request("trials/T001/evidence?points=A2,P2&start_s=30&end_s=40")[1]
        self.assertEqual([r["value"] for r in data["items"]], [False, None])
        self.assertEqual(self.request("trials/T001/timeline?limit=2")[1]["next_cursor"], 2)
        self.assertEqual(self.request("truth_private")[0], 404)
        self.assertEqual(self.request("trials/T001/evidence?points=X")[0], 400)
        self.assertEqual(self.request("trials/T002")[0], 404)
        self.assertEqual(self.request("trials","POST")[0], 501)
