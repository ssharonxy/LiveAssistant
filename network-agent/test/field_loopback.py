"""Run a local hub and two field nodes using only synthetic snapshot files."""
import datetime as dt
import json
import socket
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from urllib.request import build_opener, ProxyHandler, Request


def endpoint():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return "127.0.0.1:%d" % sock.getsockname()[1]


def run(root, binary):
    def write(name, data):
        path = root / name
        path.write_text(json.dumps(data))
        return str(path)

    def openssl(*args):
        subprocess.run(["openssl", *args], cwd=root, check=True,
                       stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)

    def issue(name, san):
        openssl("req", "-new", "-nodes", "-newkey", "rsa:2048", "-subj",
                "/CN=" + name, "-keyout", name + ".key", "-out", name + ".csr")
        (root / (name + ".key")).chmod(0o600)
        (root / "ext").write_text("subjectAltName=" + san + "\n")
        openssl("x509", "-req", "-in", name + ".csr", "-CA", "root.crt",
                "-CAkey", "root.key", "-CAcreateserial", "-days", "1",
                "-extfile", "ext", "-out", name + ".crt")
        return dict(ca=str(root / "root.crt"), cert=str(root / (name + ".crt")),
                    key=str(root / (name + ".key")))

    openssl("req", "-x509", "-nodes", "-newkey", "rsa:2048", "-days", "1",
            "-subj", "/CN=loopback", "-keyout", "root.key", "-out", "root.crt")
    hub, ui = endpoint(), endpoint()
    nodes = ["left", "right"]
    tls = {n: issue(n, "DNS:" + n + ".field") for n in nodes}
    center = issue("hub", "IP:127.0.0.1")
    start = dt.datetime.now(dt.timezone.utc)
    scope = dict(session_id="S1", trial_id="T1", graph_rev="g1",
                 authorized_until=(start + dt.timedelta(minutes=2)).isoformat())
    grants = [dict(scope, collector_id=n, dns_name=n + ".field", sources=["mic"]) for n in nodes]
    config = write("hub.json", dict(center, listen=hub, grants=grants))
    jobs = []
    web = root / "static"
    web.mkdir()

    def launch(n, *args):
        jobs.append(subprocess.Popen([binary, "-static", str(web), "-settings",
                                      str(root / n / "settings.json"), *args], cwd=root))

    try:
        launch("center", "-addr", ui, "-hub-config", config)
        for n in nodes:
            sample = write(n + ".sample", dict(source_id="mic", observed_at=start.isoformat(),
                                               values={"audio_ok": n == "left"}))
            src = dict(source_id="mic", point_id="A1", boundary="input", adapter="snapshot",
                       snapshot_file=sample, metrics={"audio_ok": "boolean"}, interval_s=5, verified=True)
            record = dict(scope, collector_id=n, purpose="field", mode="LIVE", sources=[src],
                          trial_start_utc=start.isoformat(), stream_session_id="test", clock_source="local",
                          clock_error_ms=0, output_dir=str(root / "recordings"))
            launch(n, "-headless", "-record", write(n + ".json", record), "-report-config",
                   write(n + ".report", dict(tls[n], hub=hub)))

        client = build_opener(ProxyHandler({}))

        def get(route, token=""):
            req = Request("http://" + ui + "/api/v1/" + route, headers={"X-LiveAssistant-Token": token})
            with client.open(req, timeout=2) as res:
                return json.load(res)

        deadline = time.monotonic() + 12
        while time.monotonic() < deadline:
            if any(job.poll() is not None for job in jobs):
                raise RuntimeError("process exited early")
            try:
                token = get("session")["token"]
                rows = get("agents", token)["data"]
            except OSError:
                time.sleep(.2)
                continue
            if len(rows) == 2:
                values = {n: get("devices/mic?collector_id=" + n, token)["data"]
                          ["latest"]["values"].get("audio_ok") for n in nodes}
                if values == {"left": True, "right": False}:
                    print("PASS: two mTLS agents, identical source IDs, distinct readings")
                    jobs[-1].terminate()
                    jobs[-1].wait(timeout=5)
                    time.sleep(16)
                    remaining = get("agents", token)["data"]
                    if [r["collector_id"] for r in remaining] != ["left"]:
                        raise RuntimeError("offline node not isolated")
                    print("PASS: offline node expired independently")
                    return
            time.sleep(.3)
        raise RuntimeError("two reports not visible")
    finally:
        for job in reversed(jobs):
            if job.poll() is None:
                job.terminate()
            try:
                job.wait(timeout=5)
            except subprocess.TimeoutExpired:
                job.kill()
                job.wait()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        run(Path(tmp).resolve(), str(Path(sys.argv[1]).resolve()))
