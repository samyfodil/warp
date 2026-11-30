#!/usr/bin/env python3
"""Condense hotprof.py output to the hot instructions (share >= threshold %) with 2 lines of context,
marking jump targets and BACK edges relative to the first function's base.
usage: hotloop.py <hotprof output> [threshold%=1.0]"""
import re, sys
f, thr = sys.argv[1], float(sys.argv[2]) if len(sys.argv) > 2 else 1.0
base = None; rows = []
for l in open(f):
    h = re.match(r'=== fn\d+ @ (0x[0-9a-f]+)', l)
    if h and base is None: base = int(h.group(1), 16)
    m = re.match(r'\s*([0-9.]+)%\s+\+(0x[0-9a-f]+)\s+(\S+)\s*(.*?)\s*#*\s*$', l)
    if m: rows.append((float(m.group(1)), int(m.group(2),16), m.group(3), m.group(4).strip()))
keep = set()
for i, r in enumerate(rows):
    if r[0] >= thr: keep.update(range(max(0, i-2), min(len(rows), i+3)))
prev = None
for i in sorted(keep):
    if prev is not None and i != prev + 1: print("        ...")
    p, off, op, a = rows[i]
    j = re.search(r'0x([0-9a-f]{8,})', a) if op.startswith('j') else None
    note = ""
    if j and base: t = int(j.group(1), 16) - base; note = f"   -> +{t:#06x}" + ("  BACK" if t < off else "")
    print(f"{p:5.1f}%  +{off:#06x}  {op:<9} {a:<44}{note}")
    prev = i
