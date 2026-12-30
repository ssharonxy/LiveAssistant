#!/bin/sh
# Dedicated temporary MOCK services. No live profiles, no fallback in the PyRCA check.
set -eu
umask 077
cd "$(dirname "$0")/.."
unset LIVEASSISTANT_LOCAL_MODEL
export PYTHONDONTWRITEBYTECODE=1
work=$(mktemp -d "${TMPDIR:-/tmp}/live-web.XXXXXXXX")
echo "MOCK: $work"
python3 - <<'PY'
import socket,sys
if sys.version_info[:2]!=(3,11): raise SystemExit("Activate the verified Python 3.11 environment")
for port in (17890,17891):
    with socket.socket() as s: s.bind(("127.0.0.1",port))
PY
node -e "require('playwright')"
python3 research/check_pyrca.py > "$work/verified.json"
go build -o "$work/agent" ./network-agent
root="$work/model"
sh research/reproduce_e1.sh "$root"
cleanup(){
    for pid in ${agent:-} ${evidence:-}; do kill "$pid" 2>/dev/null || true; done
    wait || true
}
trap cleanup EXIT
trap 'exit 1' INT TERM
python3 research/evidence.py "$root/mock.db" > "$work/python.log" 2>&1 &
evidence=$!
"$work/agent" -static frontend/src -archives "$root/archives" -reviews "$work/reviews.jsonl" -settings "$work/settings.json" > "$work/agent.log" 2>&1 &
agent=$!
python3 - <<'PY'
import time,socket
for port in (17890,17891):
    for _ in range(60):
        try:
            with socket.create_connection(("127.0.0.1",port),timeout=.3):break
        except OSError: time.sleep(.2)
    else: raise SystemExit("MOCK service unavailable")
PY
kill -0 "$agent" && kill -0 "$evidence" || exit 1
MOCK_EXPORTS="$work/downloads" node --test frontend/test/research.browser.cjs
python3 research/check_replay.py "$root" "$work/downloads/e1_plan.json" "$work/downloads/e1_pyrca.json"
