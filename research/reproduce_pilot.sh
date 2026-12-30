#!/bin/sh
# A separate protocol, on the same neutral MOCK schedule as the E1 comparison.
set -eu
umask 077
case "${1:-}" in /*) root=$1 ;; *) echo 'Use an absolute MOCK root from reproduce_e1.sh' >&2; exit 2;; esac
cd "$(dirname "$0")/.."
export PYTHONDONTWRITEBYTECODE=1
unset LIVEASSISTANT_LOCAL_MODEL
for split in development blind; do
    python3 research/benchmark.py freeze "$root/mock.db" "$root/public/schedule.json" "$root/$split-pilot.json" \
      --split "$split" --methods e2_intent e3_window_1 e3_window_2 --masks all no_V0 no_V2 no_P2
    python3 research/benchmark.py run "$root/mock.db" "$root/$split-pilot.json" "$root/$split-pilot"
    python3 research/evaluate.py "$root/$split-pilot" "$root/truth_private/labels.jsonl" "$root/$split-pilot-report"
done
