#!/bin/sh
# Disposable local MOCK study. Deliberately separate inference and scoring processes.
set -eu
umask 077
if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
    echo "Usage: sh research/reproduce.sh /absolute/new/directory [--serve]" >&2
    exit 2
fi
case "$1" in /*) root=$1 ;; *) echo "Absolute destination required" >&2; exit 2 ;; esac
case "${2:-}" in ""|--serve) ;; *) exit 2 ;; esac
cd "$(dirname "$0")/.."
export PYTHONDONTWRITEBYTECODE=1
unset LIVEASSISTANT_LOCAL_MODEL
python3 research/demo.py "$root"
python3 research/benchmark.py freeze "$root/mock.db" "$root/public/schedule.json" "$root/frozen.json" \
  --ablations none no_alignment no_route no_aux fixed no_abstention
python3 research/benchmark.py run "$root/mock.db" "$root/frozen.json" "$root/results"
python3 research/evaluate.py "$root/results" "$root/truth_private/labels.jsonl" "$root/report"
echo "MOCK · $root/report/report.md"
if [ "${2:-}" = "--serve" ]; then
    go build -o "$root/agent" ./network-agent
    python3 research/evidence.py "$root/mock.db" &
    evidence=$!
    trap 'kill "$evidence" 2>/dev/null || true' EXIT
    sleep 1
    kill -0 "$evidence"
    echo 'MOCK · http://127.0.0.1:17890/assistant.html?trial_id=T1031&start_s=30&end_s=40'
    "$root/agent" -static frontend/src -archives "$root/archives" -reviews "$root/reviews.jsonl" -settings "$root/settings.json"
fi
