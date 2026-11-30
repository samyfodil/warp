# Prints CPython's cmath special-value tables as JSON: for each function that has one, the result
# or the error for every (real class, imaginary class) pair with a non-finite part, in CPython's
# class order (-inf, negative, -0, +0, positive, +inf, nan). The entries a function computes from
# the actual value (an infinite real part with a finite nonzero imaginary one, for exp, cosh, sinh,
# tanh and rect) are marked "computed".
import cmath, json, math, struct

classes = [-math.inf, -2.5, -0.0, 0.0, 2.5, math.inf, math.nan]
computed = {"exp", "cosh", "sinh", "tanh", "rect"}

def bits(x):
    return struct.unpack("<Q", struct.pack("<d", x))[0]

out = {}
for name in ["acos", "acosh", "asinh", "atanh", "cosh", "exp", "log", "sinh", "sqrt", "tanh", "rect"]:
    fn = getattr(cmath, name)
    table = []
    for i, x in enumerate(classes):
        row = []
        for j, y in enumerate(classes):
            if math.isfinite(x) and math.isfinite(y):
                row.append(None)
                continue
            if name in computed and math.isinf(x) and math.isfinite(y) and y != 0:
                row.append("computed")
                continue
            try:
                z = fn(x, y) if name == "rect" else fn(complex(x, y))
                row.append([bits(z.real), bits(z.imag)])
            except ValueError:
                row.append("ValueError")
            except OverflowError:
                row.append("OverflowError")
        table.append(row)
    out[name] = table
print(json.dumps(out))
