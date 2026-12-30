#!/bin/sh
# Fresh, isolated Python 3.11 inference environment. Pass a local wheelhouse to work offline.
set -eu
umask 077
[ "$#" -ge 2 ] && [ "$#" -le 3 ] && [ ! -e "$1" ] || { echo 'usage: sh research/setup_pyrca.sh NEW_ENV PYRCA_WHEEL [WHEELHOUSE]' >&2; exit 2; }
dest=$1
wheel=$2
here=$(cd "$(dirname "$0")" && pwd)
unset PYTHONPATH PYTHONHOME
export PYTHONNOUSERSITE=1 PYTHONDONTWRITEBYTECODE=1
python3.11 - "$wheel" <<'PY'
import pathlib,hashlib,sys
if sys.version_info[:2]!=(3,11) or hashlib.sha256(pathlib.Path(sys.argv[1]).read_bytes()).hexdigest()!='994b09621ff1bc33bdc9ac6dcad64eb2f30d59f6ab6fa824ace0e8aa966b9458':
    raise SystemExit("Need Python 3.11 and verified sfr_pyrca 1.0.1 wheel")
PY
mkdir "$dest"
python3.11 -m venv "$dest"
py="$dest/bin/python"
if [ "$#" = 3 ]; then set -- --no-index --find-links "$3"; else set --; fi
# Install only the reviewed Bayesian inference subset, not optional PyRCA modules.
"$py" -m pip install --disable-pip-version-check --only-binary=:all: --no-deps "$@" -r "$here/requirements-py311.txt" "$wheel"
"$py" "$here/check_pyrca.py" > "$dest/verified.json"
