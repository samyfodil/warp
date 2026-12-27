# Instructions that let go of 256 or more temporaries at once: the targets of an inlined
# comprehension with that many, as in test_listcomps' test_code_replace_extended_arg, in a module, a
# function and a class body.

def names(n):
    return ", ".join(f"x{i}" for i in range(n))


def body(n):
    ns = names(n)
    assigns = "; ".join(f"x{i} = {i}" for i in range(n))
    return f"{assigns}\n[({ns}) for {ns} in (range({n}),)]\ny = [{ns}]\n"


def indent(src):
    return "".join("    " + line + "\n" for line in src.splitlines())


for n in (255, 256, 257, 300, 600):
    want = list(range(n))
    g = {}
    exec(body(n), g)
    print(n, "module", g["y"] == want)
    g = {}
    exec("def f():\n" + indent(body(n)) + "    return y\nout = f()\n", g)
    print(n, "function", g["out"] == want)
    g = {}
    exec("class C:\n" + indent(body(n)), g)
    print(n, "class", g["C"].y == want)


# Each target holds the last reference to its object, which dies where the comprehension ends.
class D:
    dels = 0

    def __del__(self):
        D.dels += 1


for n in (255, 256, 257, 300, 600):
    ns = names(n)
    g = {}
    exec(f"def f(it):\n    return [0 for {ns} in it]\n", g)
    f = g["f"]
    counts = set()
    for _ in range(70):
        D.dels = 0
        f(tuple(D() for _ in range(n)) for _ in range(1))
        counts.add(D.dels)
    print(n, "dels", sorted(counts))
