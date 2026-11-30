#!/bin/bash
# suite.sh <rounds> <arm>=<command> ...: runs every benchmark in suite/ under each arm, in alternating
# order each round, and writes one line per (round, arm, benchmark, seconds, result) to stdout, the
# format ab.sh writes for shapes.py; `table.py <base arm>` summarizes it. A command is run as
# `<command> <file>`. A run that exits nonzero, times out or prints no timing reports "fail".
#
#   PYBENCH_ONLY="nbody richards"   run only these benchmarks
#   PYBENCH_TIMEOUT=600             seconds per run
#   PYBENCH_COUNT=instructions      report the run's user-space instructions (perf stat, whole process)
#                                   instead of its seconds: robust to load on a busy Linux box
#
#   scripts/pybench/suite.sh 3 cpython=/path/to/python3.12 warp="./warp py" | python3 scripts/pybench/table.py cpython
set -eo pipefail
dir=$(cd "$(dirname "$0")" && pwd)
rounds=$1
shift
arms=("$@")
benches=${PYBENCH_ONLY:-$(cd "$dir/suite" && ls *.py | sed 's/\.py$//')}
counts=$(mktemp)
trap 'rm -f "$counts"' EXIT
# GNU timeout where there is one; elsewhere (macOS) the perl watchdog of ../pycorpus/one.sh.
deadline() {
	if command -v timeout > /dev/null; then
		timeout "$@"
	else
		perl -e '
		$t = shift;
		defined($p = fork) or die "fork: $!";
		if (!$p) { setpgrp; exec @ARGV or die "exec: $!" }
		$SIG{ALRM} = sub { kill "KILL", -$p; waitpid $p, 0; exit 124 };
		alarm $t;
		waitpid $p, 0;
		exit($? & 127 ? 128 + ($? & 127) : $? >> 8)' "$@"
	fi
}
for ((k = 0; k < rounds; k++)); do
	order=("${arms[@]}")
	if ((k % 2 == 1)); then
		order=()
		for ((i = ${#arms[@]} - 1; i >= 0; i--)); do order+=("${arms[$i]}"); done
	fi
	for b in $benches; do
		for arm in "${order[@]}"; do
			name=${arm%%=*}
			cmd=${arm#*=}
			run=($cmd)
			err=/dev/null
			if [ "${PYBENCH_COUNT:-}" = instructions ]; then
				run=(sudo -n perf stat -x, -e instructions:u $cmd)
				err=$counts
			fi
			if line=$(deadline "${PYBENCH_TIMEOUT:-600}" "${run[@]}" "$dir/suite/$b.py" 2> "$err" | tail -1) && [ -n "$line" ]; then
				read -r shape secs result <<< "$line"
				if [ "${PYBENCH_COUNT:-}" = instructions ]; then
					secs=$(grep instructions:u "$counts" | cut -d, -f1)
				fi
				echo "$k $name $shape $secs $result"
			else
				echo "$k $name $b fail"
			fi
		done
	done
done
