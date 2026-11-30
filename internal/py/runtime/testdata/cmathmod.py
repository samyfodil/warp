import cmath, math
print(sorted(n for n in dir(cmath) if not n.startswith('__')))
specials = [-math.inf, -2.5, -0.0, 0.0, 2.5, math.inf, math.nan]
names = ['acos', 'acosh', 'asin', 'asinh', 'atan', 'atanh', 'cos', 'cosh', 'exp', 'log', 'log10', 'sin', 'sinh', 'sqrt', 'tan', 'tanh']


def show(z):
    # Special values exactly; others to 12 significant digits (the last bits are libm's).
    if isinstance(z, complex):
        return show(z.real) + ',' + show(z.imag)
    if math.isnan(z) or math.isinf(z) or z == 0:
        return repr(z)
    return format(z, '.12g')


for name in names:
    fn = getattr(cmath, name)
    row = []
    for x in specials:
        for y in specials:
            try:
                row.append(show(fn(complex(x, y))))
            except (ValueError, OverflowError) as e:
                row.append(type(e).__name__)
    print(name, ' '.join(row))
for x, y in [(0.3, 0.4), (-1.5, 2.25), (1e-310, 1e-310), (1e308, 1e308), (1.0, 0.0), (-1.0, -0.0), (710.0, 0.5), (-710.0, 0.5), (0.0, 1.0)]:
    out = []
    for name in names:
        try:
            out.append(show(getattr(cmath, name)(complex(x, y))))
        except (ValueError, OverflowError) as e:
            out.append(type(e).__name__)
    print(x, y, ' '.join(out))
for a in [(1, 0), (0, 0), (-1, 0), (1e308, 1e308), (math.inf, math.nan), (3, 4)]:
    z = complex(*a)
    try:
        print(a, show(cmath.phase(z)), [show(v) for v in cmath.polar(z)])
    except OverflowError as e:
        print(a, 'OverflowError', e)
for r, phi in [(1, 0.5), (-1, -0.0), (math.inf, 0.0), (math.inf, 1.0), (-math.inf, 2.0), (2.0, math.inf), (0.0, math.inf), (math.nan, 1.0)]:
    try:
        print(r, phi, show(cmath.rect(r, phi)))
    except ValueError as e:
        print(r, phi, 'ValueError', e)
print(cmath.isclose(1 + 1j, 1 + 1.0000000001j), cmath.isclose(1j, 1.1j, rel_tol=0.2), cmath.isclose(0, 1e-10, abs_tol=1e-9), cmath.isclose(complex(math.inf, 0), complex(math.inf, 0)))
for bad in [lambda: cmath.isclose(1, 2, rel_tol=-1), lambda: cmath.sqrt('x'), lambda: cmath.log(0), lambda: cmath.log(1, 1), lambda: cmath.atanh(1), lambda: cmath.exp(1000), lambda: cmath.phase(complex(1e308, 1e-320 * 1e-10 + 5e-324))]:
    try:
        print(bad())
    except Exception as e:
        print(type(e).__name__, e)
print(show(cmath.log(8, 2)), show(cmath.log(-1)), show(cmath.log10(100j)), cmath.isfinite(1 + 1j), cmath.isinf(complex(0, math.inf)), cmath.isnan(complex(math.nan, 0)))
print(cmath.pi, cmath.e, cmath.tau, cmath.inf, cmath.nan, cmath.infj, cmath.nanj)


class C:
    def __complex__(self):
        return 1 + 2j


print(show(cmath.sqrt(C())), show(cmath.exp(2)), show(cmath.sqrt(-4)))


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
