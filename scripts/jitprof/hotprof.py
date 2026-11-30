#!/usr/bin/env python3
"""Join perf-sampled IPs with objdump of the JIT pages: per-instruction share of samples.
usage: hotprof.py <ipfile> <pagedir> [top_n]"""
import sys, os, re, subprocess, collections
ipfile, pagedir = sys.argv[1], sys.argv[2]
top = int(sys.argv[3]) if len(sys.argv) > 3 else 60
pages = []
for f in os.listdir(pagedir):
    m = re.match(r'fn(\d+)_([0-9a-f]+)\.bin$', f)
    if m:
        p = os.path.join(pagedir, f)
        pages.append((int(m.group(2), 16), os.path.getsize(p), int(m.group(1)), p))
total, inpage, hist = 0, 0, collections.Counter()
for line in open(ipfile):
    line = line.strip()
    if not line:
        continue
    try:
        ip = int(line.split()[0], 16)
    except ValueError:
        continue
    total += 1
    for base, size, fi, _ in pages:
        if base <= ip < base + size:
            inpage += 1
            hist[(fi, ip)] += 1
            break
print(f"samples: {total} total, {inpage} in JIT pages ({100*inpage/max(total,1):.1f}%)")
for base, size, fi, path in sorted(pages):
    n = sum(c for (f, _), c in hist.items() if f == fi)
    if n == 0:
        continue
    out = subprocess.run(["objdump", "-D", "-b", "binary", "-mi386:x86-64", "-Mintel",
                          f"--adjust-vma={base:#x}", path], capture_output=True, text=True).stdout
    rows = []
    for l in out.splitlines():
        m = re.match(r'\s+([0-9a-f]+):\s+((?:[0-9a-f]{2} )+)\s*(.*)$', l)
        if m:
            rows.append((int(m.group(1), 16), m.group(3).strip()))
    # attribute each sample to the instruction containing it (skid lands on the NEXT instruction;
    # we report as sampled, which is the standard perf-annotate convention)
    starts = [r[0] for r in rows]
    per = collections.Counter()
    import bisect
    for (f, ip), c in hist.items():
        if f != fi:
            continue
        k = bisect.bisect_right(starts, ip) - 1
        if k >= 0:
            per[k] += c
    print(f"\n=== fn{fi} @ {base:#x}: {n} samples ({100*n/max(inpage,1):.1f}% of JIT) ===")
    hot = sorted(per.items(), key=lambda kv: -kv[1])[:top]
    lo = min(k for k, _ in hot); hi = max(k for k, _ in hot)
    for k in range(max(lo - 2, 0), min(hi + 3, len(rows))):
        c = per.get(k, 0)
        bar = "#" * int(60 * c / max(per.values()))
        print(f"{100*c/n:5.1f}%  +{rows[k][0]-base:#06x}  {rows[k][1]:<48} {bar}")
