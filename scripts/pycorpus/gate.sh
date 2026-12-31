#!/usr/bin/env bash
# The Python corpus gate: run.sh's corpus on the interpreter, under -X native=eager (every function's
# baseline code linked at its first run, start-up included) and under -X native (linked once hot: 64
# runs or loop back edges, entered mid-run), each native leg compared with the interpreter's by
# cmp.py; the divergent modules rerun twice on every leg, and a module counts only when it diverges
# every time. Exit status 0 when none does and both native legs ran baseline code.
#
#   scripts/pycorpus/gate.sh <warp> <Lib/test dir> <out dir> [CPython results dir]
#
# The last line is the verdict: "python divergences after reruns: N modules ...". Each native leg's
# -X jitstats totals show it ran baseline code: a leg that linked or entered none fails the gate.
# With a CPython results dir (run.sh under CPython 3.12.3) it also prints the interpreter leg's
# parity. PYCORPUS_ONLY=<file> gates only the modules it lists.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
warp=${1:?usage: gate.sh <warp> <Lib/test dir> <out dir> [CPython results dir]}
tests=${2:?usage: gate.sh <warp> <Lib/test dir> <out dir> [CPython results dir]}
out=${3:?usage: gate.sh <warp> <Lib/test dir> <out dir> [CPython results dir]}
cpy=()
[ -n "${4:-}" ] && [ -d "$4" ] && cpy=(--cpython "$4")
mkdir -p "$out"
rm -rf "$out"/py-* "$out"/div*.txt "$out"/cmp*.txt

only=${PYCORPUS_ONLY:-}
legs() { # <suffix> [PYCORPUS_ONLY file]
  PYCORPUS_ONLY=${2:-$only} "$here/run.sh" "$warp" "$tests" "$out/py-base$1"
  PYCORPUS_ONLY=${2:-$only} "$here/run.sh" "$warp" "$tests" "$out/py-eager$1" -X native=eager -X jitstats
  PYCORPUS_ONLY=${2:-$only} "$here/run.sh" "$warp" "$tests" "$out/py-native$1" -X native -X jitstats
}

# compare <suffix>: the modules either native leg diverges on from the bytecode leg, in $out/div<suffix>.txt.
compare() {
  python3 -I "$here/cmp.py" "$out/py-base$1" "$out/py-eager$1" --list "$out/dive$1.txt" ${2:+"${cpy[@]}"} > "$out/cmp$1.txt"
  python3 -I "$here/cmp.py" "$out/py-base$1" "$out/py-native$1" --list "$out/divn$1.txt" > "$out/cmpn$1.txt"
  sort -u "$out/dive$1.txt" "$out/divn$1.txt" > "$out/div$1.txt"
}

jitstats() { cat "$1"/*.err | awk -F'[= ]' '/^warp jit: compiled=/ {c += $4; n += $6} END {printf "%d functions linked, %d native entries", c, n}'; }

legs ""
echo "   interpreter leg: $(ls "$out/py-base" | grep -c '\.err$') modules  $(date +%T)"
vacuous=0
for leg in eager native; do
  s=$(jitstats "$out/py-$leg")
  echo "   $leg leg: $s"
  case $s in 0\ *|*\ 0\ native*) vacuous=1; echo "   $leg leg ran no baseline code" ;; esac
done
compare "" ${cpy[@]+cpy}
head -40 "$out/cmp.txt"
echo "   native (hot) leg:"
head -40 "$out/cmpn.txt"
div="$out/div.txt"
for r in 1 2; do
  [ -s "$div" ] || break
  legs "-r$r" "$div"
  compare "-r$r"
  div="$out/div-r$r.txt"
done
n=0
[ -s "$div" ] && n=$(wc -l < "$div")
echo "   python divergences after reruns: $n modules $([ -s "$div" ] && tr '\n' ' ' < "$div")"
[ "$n" -eq 0 ] && [ "$vacuous" -eq 0 ]
