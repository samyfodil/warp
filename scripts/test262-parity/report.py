#!/usr/bin/env python3
# Joins our engine's per-test verdicts (corpus_all.txt) with Node's verdicts (node_verdicts.txt) and
# emits a V8-parity report. Actionable gap = {we != pass} AND {Node == PASS}.
import sys, collections

ours_f, node_f, out_f = sys.argv[1], sys.argv[2], sys.argv[3]

ours = {}
for line in open(ours_f):
    line = line.rstrip("\n")
    if not line: continue
    b, rel = line.split("\t", 1)
    ours[rel] = b

node = {}
for line in open(node_f):
    line = line.rstrip("\n")
    if not line: continue
    v, rel = line.split("\t", 1)
    node[rel] = v

PASS = "pass"
RUN_FAILS = {"assert_fail","ref_error","type_error","throw_other","neg_no_throw",
             "async_no_done","engine_error","panic","load_error","timeout"}

total = len(ours)
our_pass = sum(1 for b in ours.values() if b == PASS)
our_skip = sum(1 for b in ours.values() if b == "compile_skip")
our_runfail = sum(1 for b in ours.values() if b in RUN_FAILS)

# actionable: we don't pass, Node passes
def area(rel):
    # test/<tree>/<area>/...  -> tree/area
    parts = rel.split("/")
    return "/".join(parts[1:4]) if len(parts) >= 4 else "/".join(parts[1:])

gap_runfail = []   # compiled but wrong, Node passes -> real bug
gap_skip = []      # didn't compile, Node passes -> feature gap
ours_stricter = [] # we pass, Node fails (rare; we're different)
we_ahead = 0       # we fail AND Node fails because NODE LACKS the feature (Temporal etc.) - not a gap
legacy = []        # we fail AND Node fails, genuine legacy/shared
node_skipped = 0

# Node v23 lacks these Stage-3 proposals that we implement -> "Node fails" there means we're ahead.
NODE_MISSING = ("/Temporal/",)

# Same thing, one file at a time: Node PASSES these only because it lacks a feature we have, which
# makes the harness skip the case that fails for us. Not a gap, and not fixable by changing us.
AHEAD_FILES = {
    # testTypedArray.js adds its immutable-ArrayBuffer argument factory only when
    # ArrayBuffer.prototype.transferToImmutable exists. Node v23 has no immutable ArrayBuffers, so it
    # never runs that case; we do, and a species constructor handing slice an immutable destination is
    # a TypeError under the proposal (TypedArrayCreateFromConstructor, accessMode ~write~).
    "test/built-ins/TypedArray/prototype/slice/speciesctor-return-same-buffer-with-offset.js",
}

for rel, b in ours.items():
    nv = node.get(rel)
    if b == PASS:
        if nv == "FAIL":
            ours_stricter.append(rel)
        continue
    # we don't pass
    if nv == "PASS":
        if rel in AHEAD_FILES: we_ahead += 1
        elif b == "compile_skip": gap_skip.append(rel)
        else: gap_runfail.append((b, rel))
    elif nv == "FAIL":
        if any(m in rel for m in NODE_MISSING): we_ahead += 1
        else: legacy.append(rel)
    elif nv == "SKIP" or nv is None:
        node_skipped += 1

def by_area(items, key=lambda x: x):
    c = collections.Counter(area(key(i)) for i in items)
    return c.most_common()

L = []
def w(s=""): L.append(s)

w("# test262 V8-parity report")
w()
w(f"Corpus: **{total}** tests (language + built-ins + intl402). Node: v23.11.1.")
w()
w("## Our engine")
w(f"- PASS: **{our_pass}** ({100*our_pass/total:.1f}%)")
w(f"- run-fail (compiled, wrong result): **{our_runfail}**")
w(f"- compile-skip (didn't parse/compile — feature gaps): **{our_skip}**")
w()
w("## Parity gap vs Node (the actionable diff)")
w(f"- **{len(gap_runfail)+len(gap_skip)}** tests: **Node passes, we fail** → THE GAP TO CLOSE")
w(f"  - {len(gap_runfail)} compiled but wrong result (bugs)")
w(f"  - {len(gap_skip)} did not compile (missing features)")
w(f"- {we_ahead} tests: **Node lacks the feature** (Temporal, immutable ArrayBuffer) → we're ahead, not a gap")
w(f"- {len(legacy)} tests: we fail AND Node fails → genuine legacy/unwinnable (ignore)")
w(f"- {node_skipped} tests: still uncovered by the Node runners (module/async ARE covered via the subprocess runner)")
w(f"- {len(ours_stricter)} tests: we pass but Node fails (only meaningful if our-pass set were Node-checked)")
w()
w("## Real bugs (compiled, wrong, Node-pass) — by area")
for ar, n in by_area([r for _,r in gap_runfail]):
    w(f"- {n:5d}  {ar}")
w()
w("## Real bugs — by failure bucket")
bc = collections.Counter(b for b,_ in gap_runfail)
for b, n in bc.most_common():
    w(f"- {n:5d}  {b}")
w()
w("## Missing features (compile-skip, Node-pass) — by area")
for ar, n in by_area(gap_skip):
    w(f"- {n:5d}  {ar}")
w()
# Everything we fail that is NOT a gap, by area and then in full: with the gap at zero this is the
# only list left worth working, and it saves the next sweep from being run just to read it.
notgap = sorted([r for r in legacy] + [r for r, b in ((r, b) for r, b in ours.items())
                                       if b != PASS and node.get(r) == "FAIL" and any(m in r for m in NODE_MISSING)]
                + [r for r in AHEAD_FILES if ours.get(r, PASS) != PASS])
w("## We fail, and it is NOT a gap (Node fails too, or Node lacks the feature) — by area")
for ar, n in by_area(notgap):
    w(f"- {n:5d}  {ar}")
w()
w("Every one of them:")
for r in notgap:
    w(f"- `{ours[r]}`  {r}")
w()
if ours_stricter:
    w("## We pass, Node fails (investigate — false pass on our side, or Node legacy)")
    for ar, n in by_area(ours_stricter):
        w(f"- {n:5d}  {ar}")
    w()
    w("Examples:")
    for r in ours_stricter[:25]:
        w(f"- {r}")
    w()

open(out_f,"w").write("\n".join(L)+"\n")
# the per-file gap list, for working a cluster and for diffing two sweeps by path
gap_f = out_f.rsplit(".",1)[0] + "_GAP.txt"
with open(gap_f,"w") as g:
    for b, rel in sorted(gap_runfail, key=lambda x: x[1]): g.write(f"{b}\t{rel}\n")
    for rel in sorted(gap_skip): g.write(f"compile_skip\t{rel}\n")
print(f"wrote {out_f}: gap={len(gap_runfail)+len(gap_skip)} (runfail={len(gap_runfail)} skip={len(gap_skip)}) we_ahead={we_ahead} legacy={len(legacy)} node_skipped={node_skipped}")
