#!/bin/bash
# record.sh WARP PORT OUTDIR APPDIR SCRIPT [perf record args]: serve a node app (APPDIR/SCRIPT, e.g. the
# Next server) with warp -perf-map, warm it with 1500 requests, then count (perf stat) and sample (perf
# record -e $EV, default instructions:u) its user instructions over 1000 more; keeps the perf map files.
# For attr.py: run with `-c 60000 --user-regs=r11,ax` on amd64 and then
#   perf script -i OUTDIR/perf.data -F ip,sym,dso > s.txt; perf script -i OUTDIR/perf.data -F ip,sym,uregs > regs.txt
#   attr.py --samples s.txt --retreg regs.txt --retreg-name r11,ax --pcs OUTDIR/perf-*.pcs --map OUTDIR/perf-*.map --ipr INSTR_PER_REQ
# On the Atoms EV=instructions:upp (PEBS) gives precise IPs and is not throttled, but its registers are not the
# sample's: take the split from a PEBS run and the kernel callers (--retreg, --retreg-pcs) from a plain one.
# A plain run over kernel.perf_event_max_sample_rate per thread is throttled unevenly across threads: pick -c
# so the JS thread stays under it (at ~1G instructions/s and the default 10000/s, -c 200000 or more).
# Needs `sudo -n perf` and a load generator `zzload -n N -c C -u URL` (ZZLOAD, default zzload on PATH).
set -u
W=$1; P=$2; O=$3; APP=$4; JS=$5; shift 5
L=${ZZLOAD:-zzload}
mkdir -p $O; rm -rf $O/cc
cd $APP
HOSTNAME=127.0.0.1 PORT=$P $W -node -tier aot -perf-map -compile-cache=$O/cc $JS > $O/server.log 2>&1 &
pid=$!
ok=0; for i in $(seq 1 3000); do curl -s -o /dev/null -w "%{http_code}" 127.0.0.1:$P/ 2>/dev/null | grep -q 200 && { ok=1; break; }; sleep 0.05; done
[ $ok = 1 ] || { echo "SERVER DID NOT COME UP"; tail -5 $O/server.log; kill $pid; exit 1; }
echo len=$(curl -s 127.0.0.1:$P/ | wc -c)
$L -n 1500 -c 10 -u http://127.0.0.1:$P/ > /dev/null
sudo -n perf stat -e instructions:u -x, -o $O/stat.txt -p $pid > /dev/null 2>&1 &
sp=$!
sudo -n perf record -e ${EV:-instructions:u} -o $O/perf.data -p $pid "$@" > $O/rec.log 2>&1 &
rp=$!; sleep 1
$L -n 1000 -c 10 -u http://127.0.0.1:$P/ > $O/load.txt
sudo -n kill -INT $(pgrep -P $sp) $(pgrep -P $rp) 2>/dev/null; wait $sp $rp 2>/dev/null
echo instr/req=$(( $(grep instructions $O/stat.txt | cut -d, -f1) / 1000 ))
tr '\n' ' ' < $O/load.txt; echo
cp /tmp/perf-$pid.map /tmp/perf-$pid.pcs /tmp/perf-$pid.ops /tmp/perf-$pid.tier2 $O/ 2>/dev/null
kill $pid; wait $pid 2>/dev/null; grep -iE "panic|fatal" $O/server.log | head -3
sudo -n chown $(id -u) $O/perf.data
