# String formatting and manipulation: f-strings with format specs, % formatting, str.format, join,
# split, replace, upper and slicing, as templating and logging code does.
import sys
import time


def bench(n):
    acc = 0
    names = ["alpha", "beta", "gamma", "delta", "epsilon"]
    for i in range(n):
        name = names[i % 5]
        s = f"{name}:{i:05d}:{i / 7:.3f}:{name!r}"
        t = "%s-%d-%x-%.2f" % (name, i, i, i * 0.5)
        u = "{0}/{1:>8}/{2:<4}|".format(name, i, i % 13)
        line = ",".join([s, t, u])
        parts = line.split(",")
        acc += len(parts[0]) + len(parts[1].upper()) + len(parts[2].replace("/", "::"))
        acc += line.count("a") + line.find("-") + len(line[3:-3])
        if name.startswith("ga") or line.endswith("|"):
            acc += 1
    return acc


if __name__ == "__main__":
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 200000
    t = time.perf_counter()
    r = bench(n)
    print("strformat", round(time.perf_counter() - t, 4), r)
