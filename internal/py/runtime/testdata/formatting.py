def total(n):
    t = 0
    for i in range(n):
        t += i
    return t


x, y, name = 42, 3.14159, "warp"
print(f"{x} {y} {name}", f"{x!r} {name!r} {name!s} {'ü'!a}", f"{x=} {y=:.2f} {name = }", f"{{literal}} {total(10)}")
print(f"{x:5d}|{x:<5}|{x:^7}|{x:>6}|{x:05}|{x:+}|{-x:+}|{x: }|{x:x}|{x:#X}|{x:#o}|{x:b}|{x:#b}|{x:c}")
print(f"{1234567:,}|{1234567:_}|{0xdeadbeef:_x}|{-1234567:010,}|{1234.5678:,.2f}|{-0.0:z.1f}|{0.5:%}|{0.125:.1%}")
print(f"{y:.3}|{y:10.4f}|{y:<10.2e}|{y:G}|{1e20:g}|{1e-5:g}|{123456789.0:g}|{0.0001234:.3g}|{100.0:.3g}|{2.5:.0f}|{3.5:.0f}")
print(f"{1.0:.3}|{123456.0:.3}|{0.1:.20f}|{1e100:.3e}|{float('inf'):f}|{float('-inf'):F}|{float('nan'):e}|{12.0:#g}|{5:.2f}|{7:e}")
print(f"{name:>10}|{name:*^12}|{name:.2}|{name:<6}!|{'a':=>3}|{True}|{True:>6}|{True:d}|{None!s:>6}")
w, p = 12, 3
print(f"{y:{w}.{p}f}|{name:{'>'}{w}}|{x:{'0'}{4}d}", f"nested {f'{x}'} done", f"{[1, 2][1]} { {'a': 1}['a'] } {(lambda: 7)()}")
items = ["a", "b"]
print(f"{', '.join(items)} {len(items):02d} {x if x > 1 else y} {x * 2:{'x'}}")
print(format(255, "x"), format(3.5, ".1f"), format("hi", "^6"), format(10), format(1234.5, ","), format(-7, "08.2f"))
print("%s %d %5.2f %x %X %o %r %%" % ("s", 42, 3.14159, 255, 255, 8, "r"), "%-6s|" % "ab", "%06.1f" % 2.25, "%+d" % 5, "%.3s" % "abcdef")
print("%(a)s-%(b)03d" % {"a": "k", "b": 7}, "%c%c" % (72, "i"), "%5s|%-5s|" % ("r", "l"), "%e" % 12345.678, "%g %g" % (0.00001, 1e7), "%#x %#o" % (255, 8))
print("%s" % (1,), "%s" % [1, 2], "%d%%" % 50, "%*d|%-*d|" % (5, 1, 4, 2), "%.2f" % 2, "%i" % 3.9, "single %s" % "x")
print("{} {} {}".format(1, "b", 3.0), "{0} {1} {0}".format("a", "b"), "{name} is {age}".format(name="Bob", age=30), "{:>8.3f}".format(y))
print("{0[1]} {1[k]} {2.real}".format([5, 6], {"k": "v"}, 7), "{!r:>6}".format("q"), "{:{}}".format("pad", 6) + "|", "{{}} {}".format(1))
p = [3, 4]
print("{0[0]}x{0[1]}".format(p), "{:,d}".format(10 ** 9), "{:b}".format(10), "{:e}".format(0.0), "{:.2%}".format(1 / 3))


class Money:
    def __init__(self, cents):
        self.cents = cents

    def __format__(self, spec):
        if spec == "short":
            return "$" + str(self.cents // 100)
        return "$" + str(self.cents / 100)

    def __str__(self):
        return "Money(" + str(self.cents) + ")"


m = Money(1250)
print(f"{m} {m:short} {m!s}", "{}|{:short}".format(m, m), format(m), "%s" % m)


class Plain:
    def __repr__(self):
        return "Plain()"


print(f"{Plain()} {Plain()!r}", "%r" % Plain())
for bad in ["{:d}".format, "{:x}".format]:
    try:
        bad(1.5)
    except ValueError as e:
        print("ValueError:", e)
for args in [("%d", "s"), ("%s %s", ("a",)), ("%s", ("a", "b"))]:
    try:
        args[0] % args[1]
    except TypeError as e:
        print("TypeError:", e)
try:
    f"{Plain():>5}"
except TypeError as e:
    print("TypeError:", e)
try:
    "{} {0}".format(1, 2)
except ValueError as e:
    print("ValueError:", e)
try:
    "{2}".format(1)
except IndexError as e:
    print("IndexError:", e)
try:
    format("s", "+")
except ValueError as e:
    print("ValueError:", e)
try:
    format(1, ".2")
except ValueError as e:
    print("ValueError:", e)
