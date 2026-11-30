# jitprof — per-instruction profile of the JIT's own code

`perf annotate` cannot see JIT pages (no symbols, no code image). `TestZZHotProfile` (internal/js/runtime)
runs one gap-map shape in a loop and dumps every native code page as `fn<idx>_<addr>.bin`; these
scripts bucket perf's sampled IPs into those pages and disassemble them.

    cd internal/js/runtime
    perf record -q -e cycles:u -c 100003 -o hp.data -- \
      env ZZ_HOTPROF=array_index_read ZZ_HOTPROF_DIR=/tmp/hp ZZ_HOTPROF_SECS=3 \
      taskset -c <pin> ./vm.test -test.run '^TestZZHotProfile$'
    perf script -i hp.data -F ip > hp.ips
    python3 ../../scripts/jitprof/hotprof.py hp.ips /tmp/hp 400 > hp.txt   # per-instruction shares
    python3 ../../scripts/jitprof/hotloop.py hp.txt 1.5                    # just the hot loop
    python3 ../../scripts/jitprof/slotchains.py hp.txt                     # window slots stored AND loaded

On a hybrid Intel CPU use `-e cpu_core/cycles/u` (P-cores). Where `perf_event_paranoid` forbids
user-level sampling, run perf under sudo:
`sudo perf record ... -- sudo -u $USER env ...`. Skid lands a sample on the instruction AFTER the slow
one, so read a hot row together with the row above it.

Two load-independent instruments that complement it (both usable while a gate is running):
- instructions per `Run`: `perf stat -e instructions` over N=1M Runs minus an N=0 run of the same binary;
- `ZZ_CODEFP=1 TestZZCodeFP -v`: a byte fingerprint per gap-map shape, to prove which shapes a change
  touches before timing anything.
