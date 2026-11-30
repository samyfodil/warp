#!/usr/bin/env bash
# one.sh <module>: run.sh's step for one module, in a fresh working directory, with run.sh's
# exported settings (out, gen, cap, PYCORPUS_TIMEOUT, PYCORPUS_MEM, WARPARGS).
m=$1
d=$(mktemp -d "$out/cwd/$m.XXXX")
cd "$d" || exit 1
# GNU timeout where there is one (exit 124); elsewhere (macOS) a perl watchdog that runs the module
# in its own process group and kills the group at the deadline, also exiting 124. The alarm lives in
# the watchdog, so a test's own signal.alarm() cannot replace or cancel it.
if command -v timeout > /dev/null; then
  timeout "$PYCORPUS_TIMEOUT" "$cap" "$PYCORPUS_MEM" -- "$out/pfx/bin/warp" $WARPARGS "$gen/$m.py" > "$out/$m.out" 2> "$out/$m.err"
  code=$?
else
  perl -e '
    $t = shift;
    defined($p = fork) or die "fork: $!";
    if (!$p) { setpgrp; exec @ARGV or die "exec: $!" }
    $SIG{ALRM} = sub { kill "KILL", -$p; waitpid $p, 0; exit 124 };
    alarm $t;
    waitpid $p, 0;
    exit($? & 127 ? 128 + ($? & 127) : $? >> 8)' "$PYCORPUS_TIMEOUT" "$cap" "$PYCORPUS_MEM" -- "$out/pfx/bin/warp" $WARPARGS "$gen/$m.py" > "$out/$m.out" 2> "$out/$m.err"
  code=$?
fi
echo "exit $code" >> "$out/$m.err"
cd "$out" || exit 1
rm -rf "$d"
