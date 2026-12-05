# cmp.py <base dir> <other dir> [--list <file>] [--cpython <dir>]: the tier divergences between two
# run.sh outputs over the same corpus. A test diverges when its verdict differs or it is missing on
# one side; a module diverges when one of its tests does, or when it ended differently (a timeout, a
# crash or a nonzero exit on one side only). --list writes the divergent modules, one per line, for a
# rerun (PYCORPUS_ONLY). --cpython adds the parity of the base run: of the tests that pass on CPython,
# how many pass. Exit status 1 when anything diverges. A test id's object addresses (a subtest's
# parameters print some) are blanked, and the verdicts of ids that then repeat compare as a multiset.
import os
import re
import sys

VERDICTS = ("pass", "fail", "error", "skip", "xfail", "xpass")
ADDRESS = re.compile(r" at 0x[0-9a-fA-F]+")


def rows(d, m):
    out = {}
    try:
        with open(os.path.join(d, m + ".out"), errors="replace") as f:
            for line in f:
                v, _, t = line.strip().partition(" ")
                if v in VERDICTS:
                    out.setdefault(ADDRESS.sub(" at 0x", t), []).append(v)
    except FileNotFoundError:
        pass
    return {t: ",".join(sorted(v)) for t, v in out.items()}


def ending(d, m):
    """How the module's process ended: ok, exit N, timeout, signal N, or missing."""
    try:
        with open(os.path.join(d, m + ".err"), errors="replace") as f:
            last = [l.strip() for l in f if l.strip()]
    except FileNotFoundError:
        return "missing"
    code = int(last[-1].split()[1]) if last and last[-1].startswith("exit ") else -1
    if code == 0:
        return "ok"
    if code == 124:
        return "timeout"
    if code > 128:
        return "signal %d" % (code - 128)
    return "exit %d" % code


def modules(d):
    return {f[:-4] for f in os.listdir(d) if f.endswith(".err")}


args = sys.argv[1:]
listfile = cpython = None
if "--list" in args:
    i = args.index("--list")
    listfile = args[i + 1]
    del args[i : i + 2]
if "--cpython" in args:
    i = args.index("--cpython")
    cpython = args[i + 1]
    del args[i : i + 2]
base, other = args

mods = sorted(modules(base) | modules(other))
divergent, ntests, nbad = [], 0, 0
for m in mods:
    a, b = rows(base, m), rows(other, m)
    ntests += len(a)
    bad = sorted(t for t in a.keys() | b.keys() if a.get(t) != b.get(t))
    ea, eb = ending(base, m), ending(other, m)
    if bad or ea != eb:
        divergent.append(m)
        nbad += len(bad)
        print("   %s: %s -> %s, %d tests" % (m, ea, eb, len(bad)))
        for t in bad[:5]:
            print("     %s -> %s  %s" % (a.get(t, "missing"), b.get(t, "missing"), t))
print("   python divergences: %d tests in %d modules / %d tests in %d modules" % (nbad, len(divergent), ntests, len(mods)))
if listfile:
    with open(listfile, "w") as f:
        f.writelines(m + "\n" for m in divergent)
if cpython:
    want = got = 0
    for m in sorted(modules(cpython)):
        c, w = rows(cpython, m), rows(base, m)
        p = [t for t, v in c.items() if v == "pass"]
        want += len(p)
        got += sum(1 for t in p if w.get(t) == "pass")
    print("   CPython parity: %d / %d of the tests CPython passes (%.1f%%)" % (got, want, 100.0 * got / max(want, 1)))
sys.exit(1 if divergent else 0)
