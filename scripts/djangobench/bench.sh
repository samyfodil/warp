#!/bin/bash
# bench.sh <rounds> <arm>=<command> ...: instructions per Django request. Each round, for each route
# (html: a template render, json: a JsonResponse) and each arm, in alternating order, benchserver.py
# runs under the arm's command (`<command> benchserver.py <port> <requests>`) twice: for WARM + 2000
# and WARM + 10000 requests (DJANGOBENCH_SIZES), sent by client.py, which checks every response against the first arm's
# (status, headers but Date, body). Writes one line per run to stdout:
#   <round> <arm> <route> <requests> <instructions> <warm-up requests>
# and table.py <base arm> turns them into instructions per request, (I(10000) - I(2000)) / 8000, and
# the fixed cost of a run (start-up, imports, exit: macOS only), I(2000) - (WARM + 2000) x that.
#
# Linux counts the server's user instructions with perf stat attached once it listens (sudo -n
# perf), under scripts/cap; macOS counts the whole process with /usr/bin/time -l.
#
#   DJANGOBENCH_ROUTES="html json"  DJANGOBENCH_WARM=500  DJANGOBENCH_PORT=8765
#   DJANGOBENCH_SIZES="2000 10000"
#   DJANGOBENCH_OUT=<dir>           where the reference responses and logs go (default: a temp dir)
#
# A CPython arm needs a build with zlib (django.core.signing imports it).
#
#   scripts/djangobench/fetch.sh
#   scripts/djangobench/bench.sh 3 cpython=python3.12 warp="./warp py" native="./warp py -X native" |
#     python3 scripts/djangobench/table.py cpython
set -eo pipefail
dir=$(cd "$(dirname "$0")" && pwd)
cap=$(cd "$dir/.." && pwd)/cap
rounds=$1
shift
arms=("$@")
routes=${DJANGOBENCH_ROUTES:-html json}
warm=${DJANGOBENCH_WARM:-500}
port=${DJANGOBENCH_PORT:-8765}
sizes=${DJANGOBENCH_SIZES:-2000 10000}
out=${DJANGOBENCH_OUT:-$(mktemp -d)}
mkdir -p "$out"
[ -d "$dir/vendor/django" ] || { echo "bench.sh: no vendor/: run fetch.sh first" >&2; exit 1; }
client=$(command -v python3)

# run <arm> <command> <route> <requests>: one server run; prints its instructions.
run() {
	local name=$1 cmd=$2 route=$3 n=$4 log="$out/$1-$3-$4" pid perf=
	rm -f "$log".*
	if [ "$(uname)" = Darwin ]; then
		(cd "$dir" && exec /usr/bin/time -l $cmd -I benchserver.py "$port" $((warm + n))) > "$log.out" 2> "$log.err" &
		pid=$!
	else
		(cd "$dir" && exec "$cap" 4G -- $cmd -I benchserver.py "$port" $((warm + n))) > "$log.out" 2> "$log.err" &
		pid=$!
		until grep -q READY "$log.out" 2> /dev/null; do
			kill -0 $pid 2> /dev/null || break
			sleep 0.05
		done
		sudo -n perf stat -x, -e instructions:u -p $pid -o "$log.perf" &
		perf=$!
		sleep 1
	fi
	if ! "$client" -I "$dir/client.py" "$port" "$route" $((warm + n)) "$out/ref-$route.txt" 2> "$log.client"; then
		echo "bench.sh: $name $route $n: $(tail -1 "$log.client")" >&2
		# macOS's pid is /usr/bin/time's, the server its child
		kill $(pgrep -P $pid) $pid 2> /dev/null || true
		wait $pid || true
		tail -5 "$log.err" >&2
		exit 1
	fi
	wait $pid || { echo "bench.sh: $name $route $n: server exit $?" >&2; tail -5 "$log.err" >&2; exit 1; }
	if [ -n "$perf" ]; then
		wait $perf
		awk -F, '/instructions/ {print $1}' "$log.perf"
	else
		awk '/instructions retired/ {print $1}' "$log.err"
	fi
}

# A first unreported run per arm and route writes the bytecode caches and, for the first arm, the
# reference responses.
for route in $routes; do
	for arm in "${arms[@]}"; do
		run "${arm%%=*}" "${arm#*=}" "$route" 0 > /dev/null
	done
done
for ((k = 0; k < rounds; k++)); do
	order=("${arms[@]}")
	if ((k % 2 == 1)); then
		order=()
		for ((i = ${#arms[@]} - 1; i >= 0; i--)); do order+=("${arms[$i]}"); done
	fi
	for route in $routes; do
		for arm in "${order[@]}"; do
			name=${arm%%=*}
			for n in $sizes; do
				c=$(run "$name" "${arm#*=}" "$route" $n)
				echo "$k $name $route $n $c $warm"
			done
		done
	done
done
