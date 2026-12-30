#!/bin/sh
set -eu
umask 077
case "${1:-}" in /*) root=$1 ;; *) echo 'Use a new absolute path' >&2; exit 2;; esac
cd "$(dirname "$0")/.."
export PYTHONDONTWRITEBYTECODE=1
unset LIVEASSISTANT_LOCAL_MODEL
python3 research/demo.py "$root"
set --
for split in development blind; do
    python3 research/benchmark.py freeze "$root/mock.db" "$root/public/schedule.json" "$root/$split.json" --controlled --split "$split" "$@"
    python3 research/benchmark.py run "$root/mock.db" "$root/$split.json" "$root/$split"
    python3 research/evaluate.py "$root/$split" "$root/truth_private/labels.jsonl" "$root/$split-report"
    set -- --selection "$root/development-report/selection.json"
done
python3 research/check_replay.py "$root"
