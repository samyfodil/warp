#!/usr/bin/env bash
# The Python corpus: CPython 3.12.3's Lib/test, one runner per test module (gen.py), each run as its
# own process with a fresh working directory, under a timeout and scripts/cap.
#
#   scripts/pycorpus/run.sh <warp> <Lib/test dir> <out dir> [warp args...]
#   scripts/pycorpus/run.sh ./warp ./cpython/Lib/test ./out/py-eager -X native=eager
#
# <out>/<module>.out holds the runner's rows, <out>/<module>.err its stderr and a final "exit N".
# The Lib/test tree sits at <out>/pfx/lib/python3.12/test beside <out>/pfx/bin/warp, as in a CPython
# install: a test that starts `sys.executable -I` finds the test package there.
#
#   PYCORPUS_JOBS=4        modules run at once
#   PYCORPUS_TIMEOUT=300   seconds per module
#   PYCORPUS_MEM=2G        memory cap per module
#   PYCORPUS_ONLY=<file>   run only the modules listed in <file>, one name per line
#
# The generator runs under python3 when there is one, else under <warp> itself.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cap=$(cd "$here/.." && pwd)/cap
warp=$(cd "$(dirname "${1:?usage: run.sh <warp> <Lib/test dir> <out dir> [warp args...]}")" && pwd)/$(basename "$1")
tests=$(cd "${2:?usage: run.sh <warp> <Lib/test dir> <out dir> [warp args...]}" && pwd)
out=${3:?usage: run.sh <warp> <Lib/test dir> <out dir> [warp args...]}
shift 3
mkdir -p "$out/pfx/bin" "$out/pfx/lib/python3.12" "$out/cwd"
out=$(cd "$out" && pwd)
cp "$warp" "$out/pfx/bin/warp"
ln -sfn "$tests" "$out/pfx/lib/python3.12/test"
gen="$out/gen"
if command -v python3 > /dev/null; then
  python3 -I "$here/gen.py" "$tests" "$gen"
else
  "$out/pfx/bin/warp" -I "$here/gen.py" "$tests" "$gen"
fi
if [ -n "${PYCORPUS_ONLY:-}" ]; then
  mods=$(sed 's/$/.py/' "$PYCORPUS_ONLY")
else
  mods=$(cd "$gen" && ls)
fi
export out gen cap
export PYCORPUS_TIMEOUT=${PYCORPUS_TIMEOUT:-300} PYCORPUS_MEM=${PYCORPUS_MEM:-2G}
export WARPARGS="$*"
for m in $mods; do echo "${m%.py}"; done | xargs -P "${PYCORPUS_JOBS:-4}" -n 1 "$here/one.sh"
