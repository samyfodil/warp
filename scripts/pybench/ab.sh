#!/bin/bash
# ab.sh [script.py] <rounds> <arm>=<command> ...: runs the script (default shapes.py; exc.py has the
# raise/catch shapes) under each arm, in alternating order each round, and writes one line per (round,
# arm, shape, seconds) to stdout. A command is run as `<command> <script>`.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
script=$dir/shapes.py
if [[ $1 == *.py ]]; then
	script=$1
	shift
fi
rounds=$1
shift
arms=("$@")
for ((k = 0; k < rounds; k++)); do
	order=("${arms[@]}")
	if ((k % 2 == 1)); then
		order=()
		for ((i = ${#arms[@]} - 1; i >= 0; i--)); do order+=("${arms[$i]}"); done
	fi
	for arm in "${order[@]}"; do
		name=${arm%%=*}
		cmd=${arm#*=}
		$cmd "$script" | while read -r shape secs result; do
			echo "$k $name $shape $secs $result"
		done
	done
done
