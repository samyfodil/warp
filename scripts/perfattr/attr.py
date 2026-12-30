#!/usr/bin/env python3
"""attr.py: where a warp process's user-space instructions go, from perf samples and warp -perf-map.

Inputs (all but --samples and --pcs optional):
  --samples F    `perf script -F ip,sym,dso` of `perf record -e instructions:u -c N -p PID`
  --pcs F        /tmp/perf-PID.pcs of that process (warp -perf-map), --map F its /tmp/perf-PID.map
  --ipr N        user instructions per request (perf stat over the same window), to scale shares
  --retreg F     `perf script -F ip,sym,uregs` of a `perf record --user-regs=r11` run of the same program
                 (its own --retreg-pcs F): kernels hold their return address in R11 (amd64; arm64: the
                 link register, --retreg-name lr), which attributes each kernel sample to its JIT site;
                 a comma list (r11,ax) tries each in turn: handCall moves R11 to AX before reusing it
  --lbr F        `perf script -F ip,sym,brstack` of a `perf record -j any,u` run (--lbr-pcs F): the
                 latest branch out of JIT code before a kernel sample, where --retreg is unavailable
  --census A B --census-reqs N   two cumulative execution-census snapshots N requests apart:
                 lines "flat ip OP count" (bytecode tier), for executions per request per op
  --chains F     `perf script -F tid,ip,sym,dso` of a `--call-graph dwarf` run: inclusive Go costs
                 (perf drops the JIT frames, so a chain shows the Go frames only)
Prints a markdown report.
"""
import argparse, bisect, collections, re, sys

TIER2_SUSPEND = {"YIELD", "YIELDSTAR", "YIELDSTARRESUME", "GENSTART"}
TIER2_DYNSCOPE = {"DIRECTEVAL", "DIRECTEVALSPREAD", "PUSHWITHENV", "WITHGET", "WITHSET", "WITHHAS", "GETENVNAME",
                  "SETENVNAME", "GETENVREF", "SETENVREF", "DELETENAME", "GETENVNAMEFORCALL"}
TIER2_MAX_INSTRS = 4000

class Code:
    __slots__ = ("start", "size", "idx", "tier", "kinds", "offs", "groups", "nins", "ops")

def parse_pcs(path):
    codes = {}
    for line in open(path):
        t = line.split()
        if len(t) < 4:
            continue
        c = Code()
        c.start, c.size, c.idx, c.tier = int(t[0], 16), int(t[1], 16), int(t[2][1:]), t[3]
        rest = t[4:]
        c.kinds = "-"
        if rest and ":" not in rest[0]:
            c.kinds, rest = rest[0], rest[1:]
        byoff = collections.OrderedDict()
        ops = []
        sec = ""  # "cold": the instructions' cold parts; "t2": the second tier's bodies
        for r in rest:
            if ":" not in r:
                sec = r
                continue
            o, pc, op = r.split(":")
            o, pc = int(o, 16), int(pc.split("@")[0])  # pc@fn: an inlined body's
            if pc >= 0 and not sec:
                ops.append(op)
            byoff.setdefault(o, []).append((pc, op, sec == "t2"))
        c.offs = sorted(byoff)
        c.groups = [byoff[o] for o in c.offs]
        c.nins = len(ops)
        c.ops = ops
        codes[c.start] = c
    starts = sorted(codes)
    return starts, codes

def parse_map(path):
    names = {}
    if not path:
        return names
    for line in open(path):
        t = line.split()
        if len(t) >= 4 and t[-1].startswith("#"):
            names[int(t[-1][1:])] = (t[2], " ".join(t[3:-1]))
    return names

class Resolver:
    def __init__(self, pcs):
        self.starts, self.codes = parse_pcs(pcs)

    def code(self, addr):
        i = bisect.bisect_right(self.starts, addr) - 1
        if i < 0:
            return None
        c = self.codes[self.starts[i]]
        if addr >= c.start + c.size:
            return None
        return c

    def site(self, addr):
        """(code, pc, op label) of addr, or None."""
        c = self.code(addr)
        if c is None:
            return None
        off = addr - c.start
        i = bisect.bisect_right(c.offs, off) - 1
        if i < 0:
            return c, -2, "<entry>"
        g = c.groups[i]
        pc, op, t2 = g[-1]
        if pc < 0:
            return c, -1, "<stubs>"
        # Instructions with no code of their own (NOPs, ops fused into the next) share its range.
        fused = [x[1] for x in g if x[0] >= 0 and x[1] != "NOP"]
        label = op if len(fused) <= 1 else "+".join(fused)
        if t2:
            label = "t2:" + label
        return c, pc, label

def tier2_declines(c):
    why = []
    for k in c.kinds.split(","):
        if k in ("async", "gen"):
            why.append(k)
        elif k == "margs":
            why.append("mapped arguments")
        elif k == "eval":
            why.append("eval body")
    if c.nins > TIER2_MAX_INSTRS:
        why.append("over %d instrs" % TIER2_MAX_INSTRS)
    ops = set(c.ops)
    if ops & TIER2_SUSPEND:
        why.append("suspension op")
    if ops & TIER2_DYNSCOPE:
        why.append("dynamic scope op")
    return ",".join(why)

SAMPLE_REG = re.compile(r"^\s*([0-9a-f]+)\s+(\S+)")
SAMPLE = re.compile(r"^\s*([0-9a-f]+)\s+(.*?)\s+\((.*)\)\s*$")

# Category rules on Go symbols, first match wins; each matches the whole symbol (sym), its part after
# the last slash (tail) or the function name alone (name).
CATS = [
    ("kernels", "sym", r"internal/jitcore\."),
    ("zlib", "sym", r"internal/zlib\.|compress/|hash/(crc32|adler32)"),
    ("GC: arena collector", "tail", r"^heap\.\(\*Tracer\)|^mem\.\(\*Memory\)\.(sweep|mark|Sweep|Mark|scan|Scan|reclaim|free)|^runtime\.\(\*VM\)\.(collect|gc|GC|trace)|^heap\.\(\*Heap\)\.(Collect|collect|Mark|mark|Sweep|sweep|Trace|trace)"),
    ("GC: Go runtime", "sym", r"^runtime\.(gc|scanobject|greyobject|markBits|findObject|heapBits|scanblock|scanstack|sweep|wbBuf|bulkBarrier|typePointers|spanOf|.*[mM]ark|.*[sS]weep|.*[sS]can|bgsweep|bgscavenge|scavenge)"),
    ("Go runtime: alloc", "sym", r"^runtime\.(mallocgc|newobject|makeslice|growslice|memclr|nextFreeFast|.*alloc|newarray|makemap|rawstring|rawbyteslice|concatstring)"),
    ("Go runtime: maps", "sym", r"^(runtime\.map|internal/runtime/maps)"),
    ("Go runtime: other", "sym", r"^(runtime|internal/runtime|sync|internal/sync|syscall)[./]"),
    ("arena alloc", "tail", r"^mem\.\(\*Memory\)\.(alloc|birth|bestFit|Alloc|take|grow|carve)|^heap\.\(\*Heap\)\.(Alloc|alloc|New|new)"),
    ("node API (Go)", "sym", r"samyfodil/warp/nodejs"),
    ("embedding API (js.Runtime)", "sym", r"samyfodil/warp/js\.|samyfodil/warp/js/"),
    ("strings/regexp/JSON", "tail", r"regexp|^strings\.|unicode|utf8|utf16|wtf8|strconv|arenastr|JSON|[jJ]son|Quote|^bytes\.|memeqbody|indexbyte|indexbody|[uU]16|[sS]tring"),
    ("property lookup (Go)", "name", r"(Prop|Member|Entry|Key|Index|Elem|Field|Slot|Proto|[cC]hain|[lL]ookup|Desc|Hash|Own|Getter|Setter|Accessor|Shape|[iI]ntern|[pP]roperty|Cell|[pP]roxy|^ph[A-Z])"),
    ("exits + call machinery (Go)", "name", r"(drive|Exit|exit|[cC]all|[sS]tep|[eE]nter|RunAt|Goroutine|[hH]andoff|dispatch|baselineOp|Native|native|Frame|frame|Resume|resume|Invoke|invoke|Run|Microtask|microtask|[pP]romise|Job|job|Return|Throw|throw|Op$|op$)"),
    ("other Go", "sym", r"."),
]
CATS = [(n, t, re.compile(r)) for n, t, r in CATS]
_catcache = {}

def category(sym):
    c = _catcache.get(sym)
    if c is None:
        tail = sym.rsplit("/", 1)[-1]
        k = tail.find(".")
        parts = {"sym": sym, "tail": tail, "name": tail[k + 1:] if k >= 0 else tail}
        c = next(n for n, t, r in CATS if r.search(parts[t]))
        _catcache[sym] = c
    return c

# Boundaries a Go sample's chain is classified by, innermost first: the first that a frame matches.
CONTEXTS = [
    ("GC (arena collector)", re.compile(r"heap\.\(\*Tracer\)|\(\*VM\)\.collect|mem\.\(\*Memory\)\.sweep")),
    ("Go called from machine code (kernel -> Go)", re.compile(r"codegen/(amd64|arm64)\.callNative|jitcore\.")),
    ("host call (Go builtins, node API)", re.compile(r"\(\*VM\)\.(callHost|hostCallOp|stepHostCall)$")),
    ("bytecode step exit (baselineOp)", re.compile(r"\(\*VM\)\.baselineOp$")),
    ("interpreter (dispatchLoop)", re.compile(r"\(\*VM\)\.dispatchLoop$")),
    ("call machinery (callSlow, Call, enterNative)", re.compile(r"\(\*VM\)\.(callSlow|Call|callNativePlain|callNativeRealm|enterNative|asyncCallOp)$")),
    ("exit loop (driveNativeExits)", re.compile(r"\(\*VM\)\.driveNative")),
    ("zlib", re.compile(r"internal/zlib")),
    ("event loop / microtasks", re.compile(r"[mM]icrotask|drainJobs|runJobs|EventLoop|eventLoop|[tT]imer")),
]

def context(chain):
    for f in chain:
        for name, r in CONTEXTS:
            if r.search(f):
                return name
    return "chain cut at " + short(chain[-1])

def short(sym):
    return sym.replace("github.com/samyfodil/warp/", "")

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--samples", required=True)
    ap.add_argument("--pcs", required=True)
    ap.add_argument("--map")
    ap.add_argument("--ipr", type=float, default=0)
    ap.add_argument("--retreg")
    ap.add_argument("--retreg-pcs")
    ap.add_argument("--retreg-name", default="r11")
    ap.add_argument("--lbr")
    ap.add_argument("--lbr-pcs")
    ap.add_argument("--census", nargs=2)
    ap.add_argument("--census-reqs", type=float, default=1)
    ap.add_argument("--chains")
    ap.add_argument("--top", type=int, default=40)
    a = ap.parse_args()

    res = Resolver(a.pcs)
    names = parse_map(a.map)

    total = 0
    cat = collections.Counter()
    gosym = collections.Counter()
    jit_fn = collections.Counter()
    jit_op = collections.Counter()
    jit_site = collections.Counter()
    unresolved = 0
    for line in open(a.samples):
        m = SAMPLE.match(line)
        if not m:
            continue
        total += 1
        ip, sym, dso = int(m.group(1), 16), m.group(2), m.group(3)
        if "memfd:warp-code" in dso or (sym == "[unknown]" and res.code(ip)):
            s = res.site(ip)
            if s is None:
                unresolved += 1
                cat["JIT code (unresolved)"] += 1
                continue
            c, pc, label = s
            cat["JIT template code"] += 1
            jit_fn[c.idx] += 1
            jit_op[label] += 1
            jit_site[(c.idx, pc, label)] += 1
            continue
        if "[vdso]" in dso or "[kernel" in dso:
            cat["vdso/kernel"] += 1
            continue
        gosym[sym] += 1
        cat[category(sym)] += 1
    if total == 0:
        sys.exit("no samples")
    scale = (a.ipr / total) if a.ipr else 1.0
    unit = "instr/req" if a.ipr else "samples"

    def fmt(x):
        return "%.0f" % x if not a.ipr else ("%.3fM" % (x / 1e6) if x >= 1e5 else "%.1fK" % (x / 1e3))

    out = []
    P = out.append
    P("## (a) Split of user instructions per request\n")
    P("%d samples%s.\n" % (total, ", %.2fM instr/req" % (a.ipr / 1e6) if a.ipr else ""))
    jit = unresolved + sum(jit_fn.values())
    if jit and unresolved > 0.005 * jit:
        P("**WARNING: %.1f%% of the JIT samples fall outside every range of %s: the perf map files are incomplete "
          "(warp writes them to /tmp and drops lines silently when it is full or over quota) or are another process's.**\n" %
          (100.0 * unresolved / jit, a.pcs))
    P("| category | %s | share |" % unit)
    P("|---|---:|---:|")
    for n, v in cat.most_common():
        P("| %s | %s | %.1f%% |" % (n, fmt(v * scale), 100.0 * v / total))
    P("")
    P("Top Go symbols per category (self):\n")
    bycat = collections.defaultdict(list)
    for s, v in gosym.most_common():
        bycat[category(s)].append((s, v))
    for n, _ in cat.most_common():
        if n not in bycat:
            continue
        P("- **%s**: " % n + "; ".join("%s %s" % (short(s), fmt(v * scale)) for s, v in bycat[n][:8]))
    P("")

    # Kernel callers from LBR.
    kcallers = collections.defaultdict(collections.Counter)  # kernel -> (fnidx, label) counts
    if a.lbr:
        lres = Resolver(a.lbr_pcs or a.pcs)
        br = re.compile(r"0x([0-9a-f]+)/0x([0-9a-f]+)/")
        for line in open(a.lbr):
            t = line.split(None, 1)
            if len(t) < 2:
                continue
            rest = t[1]
            i = rest.find(" 0x")
            sym = rest[:i].strip() if i >= 0 else rest.strip()
            if "jitcore." not in sym:
                continue
            caller = None
            for f, to in br.findall(rest):
                s = lres.site(int(f, 16))
                if s is not None:
                    caller = (s[0].idx, s[1], s[2])
                    break
            kcallers[sym][caller] += 1

    if a.retreg:
        rres = Resolver(a.retreg_pcs or a.pcs)
        regs = [re.compile(r"\b%s:0x([0-9a-f]+)" % re.escape(n), re.I) for n in a.retreg_name.split(",")]
        for line in open(a.retreg):
            if "jitcore." not in line:
                continue
            m = SAMPLE_REG.match(line)
            if not m:
                continue
            s = None
            for reg in regs:
                r = reg.search(line)
                if r:
                    s = rres.site(int(r.group(1), 16) - 1)
                    if s is not None:
                        break
            kcallers[m.group(2)][(s[0].idx, s[1], s[2]) if s else None] += 1

    kern = {s: v for s, v in gosym.items() if "jitcore." in s}
    fn_kern = collections.Counter()
    op_kern = collections.Counter()
    site_kern = collections.defaultdict(collections.Counter)
    for k, v in kern.items():
        cc = kcallers.get(k)
        if not cc:
            continue
        n = sum(cc.values())
        for (caller), w in cc.items():
            if caller is None:
                continue
            fn_kern[caller[0]] += v * w / n
            op_kern[caller[2]] += v * w / n
            site_kern[caller][k] += v * w / n

    # (b) functions
    jk_total = sum(jit_fn.values()) + sum(kern.values())
    jk_attr = sum(jit_fn.values()) + sum(fn_kern.values())
    allfn = collections.Counter()
    for f, v in jit_fn.items():
        allfn[f] += v
    for f, v in fn_kern.items():
        allfn[f] += v
    codes_by_idx = {}
    for c in res.codes.values():
        codes_by_idx[c.idx] = c
    P("## (b) JS functions by JIT template + kernel instructions\n")
    P("Kernel instructions are split across callers by %s. Total JIT+kernel: %s %s.\n" %
      ("the kernels' return register" if a.retreg else "the LBR records (the latest branch out of JIT code before the sample)" if a.lbr else "nothing (no --retreg or --lbr)",
       fmt(jk_total * scale), unit))
    P("| # | function | source | %s | JIT | kernels | cum%% | tier-2 decline |" % unit)
    P("|---:|---|---|---:|---:|---:|---:|---|")
    cum = 0
    marks = {}
    declined_share = 0
    for rank, (f, v) in enumerate(allfn.most_common(), 1):
        cum += v
        c = codes_by_idx.get(f)
        why = tier2_declines(c) if c else "?"
        if why:
            declined_share += v
        for p in (50, 80, 90):
            if p not in marks and cum >= jk_attr * p / 100:
                marks[p] = rank
        if rank <= a.top:
            nm, src = names.get(f, ("#%d" % f, ""))
            P("| %d | %s | %s | %s | %s | %s | %.1f | %s |" % (rank, nm, src, fmt(v * scale), fmt(jit_fn[f] * scale),
                                                          fmt(fn_kern[f] * scale), 100.0 * cum / jk_attr, why))
    P("")
    P("Coverage: %s functions cover 50%%, %s cover 80%%, %s cover 90%% of the JIT+kernel instructions attributed to a function (%s of %s; the rest are kernel samples with no JIT return address, mostly handCall/handCallJS/drainJobs); %d functions have any." %
      (marks.get(50), marks.get(80), marks.get(90), fmt(jk_attr * scale), fmt(jk_total * scale), len(allfn)))
    P("Functions tier 2 declines statically (async, generator, mapped arguments, eval, suspension or dynamic-scope ops, over %d instrs) hold %.1f%% of the attributed JIT+kernel instructions.\n" %
      (TIER2_MAX_INSTRS, 100.0 * declined_share / max(jk_attr, 1)))

    # (c) ops
    execs = collections.Counter()
    site_exec = {}
    census_match = (0, 0)
    if a.census:
        A = collections.Counter()
        for line in open(a.census[0]):
            f, ip, op, n = line.split()
            A[(int(f), int(ip), op)] = int(n)
        for line in open(a.census[1]):
            f, ip, op, n = line.split()
            k = (int(f), int(ip), op)
            d = int(n) - A.get(k, 0)
            if d > 0:
                execs[op] += d / a.census_reqs
                site_exec[k] = d / a.census_reqs
        # Flat indices are the census process's: keep a function's sites only where its census ops are
        # the ops this process's code has at those instructions.
        byfn = collections.defaultdict(list)
        for (f, ip, op) in site_exec:
            byfn[f].append((ip, op))
        codes_ops = {c.idx: c.ops for c in res.codes.values()}
        bad = set()
        for f, sites in byfn.items():
            ops = codes_ops.get(f)
            if ops is None or any(ip >= len(ops) or ops[ip] != op for ip, op in sites):
                bad.add(f)
        site_exec = {k: v for k, v in site_exec.items() if k[0] not in bad}
        census_match = (len(byfn) - len(bad), len(byfn))
    P("## (c) Bytecode ops: executions, template and kernel instructions\n")
    P("Template = JIT code attributed to the op's own code range (fused groups named A+B); kernels = kernel instructions whose JIT caller is the op. Executions from the bytecode-tier census (per request).\n")
    P("| op | exec/req | template %s | kernel %s | template/exec | (template+kernel)/exec |" % (unit, unit))
    P("|---|---:|---:|---:|---:|---:|")
    labels = set(jit_op) | set(op_kern)
    rows = sorted(labels, key=lambda l: -(jit_op[l] + op_kern[l]))
    for l in rows[:70]:
        base = l.split("+")[-1].replace("t2:", "")
        e = execs.get(base, 0) if "+" not in l else 0
        tv, kv = jit_op[l] * scale, op_kern[l] * scale
        per = ("%.1f" % (tv / e)) if e and a.ipr else ""
        per2 = ("%.1f" % ((tv + kv) / e)) if e and a.ipr else ""
        P("| %s | %s | %s | %s | %s | %s |" % (l, ("%.0f" % e) if e else "", fmt(tv), fmt(kv), per, per2))
    P("")
    if execs:
        P("Ops executed most per request (census): " + ", ".join("%s %.0f" % (o, n) for o, n in execs.most_common(25)) +
          "; total %.0f ops/req.\n" % sum(execs.values()))

    # (d) kernels
    P("## (d) Kernels: instructions per request and top calling ops\n")
    P("| kernel | %s | share of kernels | top callers (op: share of its samples) |" % unit)
    P("|---|---:|---:|---|")
    ktot = sum(kern.values())
    for k, v in sorted(kern.items(), key=lambda x: -x[1])[:30]:
        cc = kcallers.get(k, collections.Counter())
        n = sum(cc.values())
        byop = collections.Counter()
        for caller, w in cc.items():
            byop[caller[2] if caller else "<no JIT caller>"] += w
        tops = ", ".join("%s %.0f%%" % (o, 100.0 * w / n) for o, w in byop.most_common(4)) if n else ""
        P("| %s | %s | %.1f%% | %s |" % (short(k).replace("internal/jitcore.", ""), fmt(v * scale), 100.0 * v / ktot, tops))
    P("")

    # (e) bulk
    if execs and a.ipr:
        P("## (e) Bulkiest templates and kernels\n")
        P("Templates by instructions per execution (ops with at least 2,000 executions/req):\n")
        P("| op | exec/req | template instr/exec | with kernels instr/exec |")
        P("|---|---:|---:|---:|")
        cand = []
        for l in labels:
            if "+" in l or l.startswith("<") or l.startswith("t2:"):
                continue
            e = execs.get(l, 0)
            if e >= 2000:
                cand.append((jit_op[l] * scale / e, (jit_op[l] + op_kern[l]) * scale / e, l, e))
        for tpe, kpe, l, e in sorted(cand, key=lambda x: -x[1])[:20]:
            P("| %s | %.0f | %.1f | %.1f |" % (l, e, tpe, kpe))
        P("")
        P("Kernels by instructions per execution of their calling op (caller attribution):\n")
        P("| kernel | calling op | op exec/req | kernel instr per op exec |")
        P("|---|---|---:|---:|")
        kr = []
        for k, v in kern.items():
            cc = kcallers.get(k, collections.Counter())
            n = sum(cc.values())
            byop = collections.Counter()
            for caller, w in cc.items():
                if caller:
                    byop[caller[2]] += w
            for o, w in byop.most_common(2):
                e = execs.get(o, 0)
                if e >= 500 and n:
                    kr.append((v * scale * w / n / e, k, o, e, v * scale * w / n))
        for per, k, o, e, tot in sorted(kr, key=lambda x: -x[4])[:20]:
            P("| %s | %s | %.0f | %.1f |" % (short(k).replace("internal/jitcore.", ""), o, e, per))
        P("")
        P("Call sites by kernel instructions (function, pc, op: the kernels they run):\n")
        P("| function | pc | op | kernel %s | exec/req | kernel instr/exec | kernels |" % unit)
        P("|---|---:|---|---:|---:|---:|---|")
        for (f, pc, l), kc in sorted(site_kern.items(), key=lambda x: -sum(x[1].values()))[:30]:
            v = sum(kc.values())
            nm = names.get(f, ("#%d" % f, ""))[0]
            e = site_exec.get((f, pc, l.split("+")[-1]))
            ks = ", ".join("%s %.0f%%" % (short(k).replace("internal/jitcore.", "").replace(".abi0", ""), 100.0 * w / v)
                           for k, w in kc.most_common(3))
            P("| %s | %d | %s | %s | %s | %s | %s |" % (nm, pc, l, fmt(v * scale), ("%.0f" % e) if e else "",
                                                     ("%.1f" % (v * scale / e)) if e else "", ks))
        P("")
        P("Hottest JIT sites (function, pc, op): template instr/req, and per execution where the census process's function of that flat index has the same ops (%d of %d census functions do):\n" % census_match)
        P("| function | pc | op | %s | exec/req | instr/exec |" % unit)
        P("|---|---:|---|---:|---:|---:|")
        for (f, pc, l), v in jit_site.most_common(25):
            nm = names.get(f, ("#%d" % f, ""))[0]
            e = site_exec.get((f, pc, l.split("+")[-1]))
            P("| %s | %d | %s | %s | %s | %s |" % (nm, pc, l, fmt(v * scale), ("%.0f" % e) if e else "",
                                                ("%.1f" % (v * scale / e)) if e else ""))
        P("")

    if a.chains:
        P("## Go exits and host calls, inclusive (dwarf call chains)\n")
        incl = collections.Counter()
        under_exit = collections.Counter()
        under_host = collections.Counter()
        n = 0
        chain = []

        ctx = collections.Counter()
        ctx_cat = collections.defaultdict(collections.Counter)

        def flush():
            if not chain:
                ctx["(no Go frames: JIT code)"] += 1
                return
            c = context(chain)
            ctx[c] += 1
            ctx_cat[c][category(chain[0])] += 1
            seen = set()
            for s in chain:
                if s not in seen:
                    seen.add(s)
                    incl[s] += 1
            for i in range(1, len(chain)):
                if chain[i].endswith("(*VM).driveNativeExits") and i > 0:
                    under_exit[chain[i - 1]] += 1
                    break
            for i in range(1, len(chain)):
                if chain[i].endswith("(*VM).callHost"):
                    j = i - 1
                    while j > 0 and ("localHostFunc" in chain[j] or "samyfodil/warp/js." in chain[j]):
                        j -= 1
                    under_host[chain[j]] += 1
                    break
        fr = re.compile(r"^\s+[0-9a-f]+\s+(.*?)\s+\(")
        for line in open(a.chains):
            if not line.strip():
                continue
            if not line.startswith("\t"):
                flush()
                n += 1
                chain = []
                continue
            m = fr.match(line)
            if m:
                chain.append(m.group(1))
        flush()
        cs = (a.ipr / n) if a.ipr else 1.0
        P("Where the Go work runs: each sample's context is the innermost frame of its chain that is one of the boundaries below; its category is its leaf's.\n")
        P("| context | %s | share | top leaf categories |" % unit)
        P("|---|---:|---:|---|")
        rows = ctx.most_common()
        if len(rows) > 24:
            rest = collections.Counter()
            for c, v in rows[23:]:
                rest.update(ctx_cat.get(c, {}))
            ctx_cat["%d other outermost frames" % (len(rows) - 23)] = rest
            rows = rows[:23] + [("%d other outermost frames" % (len(rows) - 23), sum(v for _, v in rows[23:]))]
        for c, v in rows:
            cc = ctx_cat.get(c, collections.Counter())
            P("| %s | %s | %.1f%% | %s |" % (c, fmt(v * cs), 100.0 * v / n,
                                          ", ".join("%s %s" % (k, fmt(w * cs)) for k, w in cc.most_common(5))))
        P("")
        P("Work done under driveNativeExits, by the function it called (exit handlers and the RunAt that runs JIT code):\n")
        P("| callee of driveNativeExits | %s inclusive |" % unit)
        P("|---|---:|")
        for s, v in under_exit.most_common(15):
            P("| %s | %s |" % (short(s), fmt(v * cs)))
        P("")
        P("Host calls (callHost), by the host function below the embedding layer:\n")
        P("| host function | %s inclusive |" % unit)
        P("|---|---:|")
        for s, v in under_host.most_common(15):
            P("| %s | %s |" % (short(s), fmt(v * cs)))
        P("")
        P("Go functions by inclusive instructions (excluding the frames every sample shares):\n")
        P("| function | %s inclusive | share |" % unit)
        P("|---|---:|---:|")
        k = 0
        for s, v in incl.most_common(80):
            if v > 0.97 * n:
                continue
            k += 1
            if k > 30:
                break
            P("| %s | %s | %.1f%% |" % (short(s), fmt(v * cs), 100.0 * v / n))
        P("")

    print("\n".join(out))

if __name__ == "__main__":
    main()
