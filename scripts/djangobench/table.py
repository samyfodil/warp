# table.py <base arm> < bench.sh output: instructions per request per arm and route, the median over
# rounds of (I(large) - I(small)) / (large - small), its spread, the ratio to the base arm, and the
# fixed cost of a run, I(small) - (warm + small) x per request (whole-process counts only).
import collections
import statistics
import sys

runs = collections.defaultdict(dict)
warm = 0
for line in sys.stdin:
    k, arm, route, n, count, warm = line.split()
    runs[(arm, route)].setdefault(k, {})[int(n)] = int(count)
warm = int(warm)
base = sys.argv[1] if len(sys.argv) > 1 else None
per, fixed = {}, {}
for key, rounds in runs.items():
    for r in rounds.values():
        if len(r) < 2:
            continue
        lo, hi = min(r), max(r)
        d = (r[hi] - r[lo]) / (hi - lo)
        per.setdefault(key, []).append(d)
        fixed.setdefault(key, []).append(r[lo] - (warm + lo) * d)
print(f"{'arm':<12} {'route':<6} {'instr/req':>12} {'min':>12} {'max':>12} {'rounds':>6} {'vs base':>8} {'fixed':>15}")
for (arm, route), d in sorted(per.items(), key=lambda kv: (kv[0][1], kv[0][0] != base, kv[0][0])):
    m = statistics.median(d)
    ratio = ""
    if base and (base, route) in per:
        ratio = f"{m / statistics.median(per[(base, route)]):.3f}x"
    f = statistics.median(fixed[(arm, route)])
    print(f"{arm:<12} {route:<6} {m:>12,.0f} {min(d):>12,.0f} {max(d):>12,.0f} {len(d):>6} {ratio:>8} {f:>15,.0f}")
