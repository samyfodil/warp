def series(n):
    t = 0.0
    for i in range(1, n):
        t += 1.0 / (i * i)
    return t


print(series(100))
a = 1 + 2j
b = 3 - 4j
print(a, b, 2j, -2j, 1j * 1j, a + b, a - b, a * b, a / b, b / a, a ** 2, a ** -1, a ** 0.5, 2 ** a, a ** b)
print(a.real, a.imag, a.conjugate(), abs(b), -a, +a, a == 1 + 2j, a != b, (1 + 0j) == 1, 2.0 == 2 + 0j, bool(0j), bool(1j))
print(complex(), complex(1), complex(1, 2), complex("3+4j"), complex(" (1.5-2.5j) "), complex("j"), complex("-j"), complex("2"), complex(1j, 1j), complex(real=2, imag=-1))
print(repr(complex(0.0, 0.0)), complex(-0.0, 1), complex(1e20, 1e-5), complex(float("inf"), float("nan")), complex(0, -0.0), 1.5j, 1e3j)
print(hash(1 + 0j) == hash(1), hash(2.5 + 0j) == hash(2.5), hash(1 + 1j) == hash(1 + 1j), {1j: "x"}[1j], len({1, 1 + 0j, 1.0}))
print(f"{a}", format(a, ".2f"), format(b, "10.1f"), f"{3+4j:.3g}", str(1j), "%s" % (2 + 3j))
print(sum([1j, 2, 3.5]), [x * 1j for x in range(3)], type(a).__name__, isinstance(a, complex), (5 + 0j) * (2 - 1j))
print(0j ** 0, (1 + 1j) ** 3, (2 + 0j) ** 10, 1 / 2j, (-4 + 0j) ** 2.0, (0.5 + 0j) ** -2)
import cmath

print(cmath.sqrt(-1), cmath.sqrt(4), cmath.sqrt(3 + 4j), cmath.phase(-1), cmath.polar(1j), cmath.rect(1, 0))
print(cmath.isnan(complex(float("nan"), 0)), cmath.isinf(cmath.infj), cmath.isfinite(1 + 1j), cmath.pi == 3.141592653589793)
for bad in [lambda: a < b, lambda: a // 2, lambda: a % 2, lambda: 1j / 0, lambda: 0j ** -1, lambda: complex("1+"), lambda: complex("1", 2), lambda: float(1j), lambda: int(1j)]:
    try:
        bad()
    except (TypeError, ValueError, ZeroDivisionError) as e:
        print(type(e).__name__ + ":", e)
match 1 + 2j:
    case 1 + 2j:
        print("matched complex")
print(format(1 + 2j, ">12"), format(-1.5 - 2j, "<14.2f"), format(2j, "+.1f"), format(1 + 1j, "^12"), format(1 + 2j, ".3"))
