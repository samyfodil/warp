# table.py <base arm> < ab.sh output: per shape, each arm's median seconds and, against the base arm,
# the median of the per-round paired ratios. suite.sh writes the same lines for the benchmarks in suite/
# (instruction counts with PYBENCH_COUNT=instructions, shown in billions).
import collections
import statistics
import sys

base = sys.argv[1]
t = collections.defaultdict(dict)  # (shape, arm) -> {round: seconds}
results = collections.defaultdict(set)
arms, shapes = [], []
failed = set()  # (shape, arm) with a run that failed
for line in sys.stdin:
    k, arm, shape, secs, *res = line.split()
    if secs == "fail":
        failed.add((shape, arm))
    else:
        t[(shape, arm)][int(k)] = float(secs)
        results[shape].add(" ".join(res))
    if arm not in arms:
        arms.append(arm)
    if shape not in shapes:
        shapes.append(shape)
def cell(v):
    return f"{v:14.4f}" if v < 1e6 else f"{v / 1e9:13.3f}G"


print(f"{'shape':15}" + "".join(f"{a:>14}" for a in arms) + "".join(f"{a + '/' + base:>18}" for a in arms if a != base))
for s in shapes:
    row = f"{s:15}"
    for a in arms:
        row += cell(statistics.median(t[(s, a)].values())) if t[(s, a)] else f"{'fail':>14}"
    for a in arms:
        if a == base:
            continue
        rs = [t[(s, a)][k] / t[(s, base)][k] for k in t[(s, a)] if k in t[(s, base)]]
        row += f"{statistics.median(rs):18.3f}" if rs else f"{'-':>18}"
    if any((s, a) in failed for a in arms):
        row += "   FAILED: " + " ".join(a for a in arms if (s, a) in failed)
    if len(results[s]) > 1:
        row += "   RESULTS DIFFER"
    print(row)
