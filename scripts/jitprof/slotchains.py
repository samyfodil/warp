#!/usr/bin/env python3
"""From hotprof.py output: for the hottest function, sample share by class, and every window slot
[rdi+d] that is BOTH stored and loaded in the hot region (a candidate loop-carried memory chain)."""
import re, sys, collections
secs, cur = collections.defaultdict(list), None
for l in open(sys.argv[1]):
    h = re.match(r'=== (fn\d+) @ \S+: (\d+) samples \(([0-9.]+)% of JIT\)', l)
    if h: cur = (h.group(1), float(h.group(3))); continue
    m = re.match(r'\s*([0-9.]+)%\s+\+(0x[0-9a-f]+)\s+(\S+)\s*(.*?)\s*#*\s*$', l)
    if m and cur: secs[cur].append((float(m.group(1)), int(m.group(2), 16), m.group(3), m.group(4).strip()))
(fn, share), rows = max(secs.items(), key=lambda kv: kv[0][1])
cls, slots = collections.Counter(), collections.defaultdict(lambda: [0.0, 0.0, 0, 0])
for p, off, op, a in rows:
    st = re.match(r'(?:QWORD|DWORD) PTR \[rdi\+(0x[0-9a-f]+)\],', a) if op.startswith('mov') else None
    ld = re.search(r',(?:QWORD|DWORD) PTR \[rdi\+(0x[0-9a-f]+)\]', a) if op.startswith(('mov', 'movs', 'cvt')) else None
    if st:   cls['STORE->slot'] += p; s = slots[st.group(1)]; s[0] += p; s[2] += 1
    elif ld: cls['LOAD<-slot'] += p;  s = slots[ld.group(1)]; s[1] += p; s[3] += 1
    elif re.search(r'\[rdi\+0x', a): cls[op + ' [slot operand]'] += p; s = slots[re.search(r'\[rdi\+(0x[0-9a-f]+)\]', a).group(1)]; s[1] += p; s[3] += 1
    elif op.startswith('j'): cls['branch'] += p
    else: cls[op] += p
print(f"hot {fn} = {share:.1f}% of JIT samples")
print("  " + "  ".join(f"{k} {v:.1f}%" for k, v in cls.most_common(7)))
both = sorted(((d, v) for d, v in slots.items() if v[2] and v[3]), key=lambda kv: -(kv[1][0] + kv[1][1]))
print(f"  slots STORED and LOADED in the hot region: {len(both)}")
for d, (sp, lp, sn, ln) in both[:8]:
    print(f"    [rdi+{d}]  stores {sn} ({sp:.1f}%)  loads {ln} ({lp:.1f}%)")
