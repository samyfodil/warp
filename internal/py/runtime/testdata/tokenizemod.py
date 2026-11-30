import io, tokenize, token
src = '''def f(a, b=1):
    """doc"""
    x = a + b  # comment
    return f"{x!r:>{b}} and {a=}"

class C:
    pass
'''
for t in tokenize.generate_tokens(io.StringIO(src).readline):
    print(t)
for t in tokenize.tokenize(io.BytesIO(src.encode()).readline):
    print(t.type, token.tok_name[t.exact_type], repr(t.string), t.start, t.end)

import _tokenize, warnings
warnings.simplefilter("always")
warnings.showwarning = lambda m, c, f, l, *a: print("W", c.__name__, m, f, l)
cases = [
    "x = 'abc\n", "x = '''abc\n", "if x:\n  a\n b\n", "if x:\n\ta\n        b\n", "x = (1,\n", "x = 1 +\\\n",
    "x = $\n", "x = 0777\n", "x = 0x\n", "x = 1_\n", "x = 0b2\n", "x = 0o9\n", "x = 1e\n", "x = 1.e5j\n", "x = 1if y else 2\n",
    "x = €\n", "x = a\u00a0b\n", "print(1)\x00\n", "f'{x'\n", "f'{x!r'\n", "f'{{}}{x:{y}}'\n", "f'''a\n{b}\nc'''\n", "rf'\\{x}'\n",
    "f'\\{x}'\n", "x = )\n", "x = (]\n", "x = (\n]\n", "\\x\n", "x = 1\\ \n", "async def f():\n    await x\n", "x=1\r\ny=2\r\n",
    "a = 1", "  # comment only\n\n", "def f():\n    pass\n  # c\n", "x = 'a' 'b'\n", "x = u'a' + b'c' + br'd' + Rb'e'\n",
    "x = f'{a:{b:{c}}}'\n", "x = f'{a!r=}'\n", "x = 1 if True else 2;y=3\n", "@dec\ndef f(): ...\n", "x: int = 5 ** 2 // 3 @ m\n",
    "x = '\\N{BULLET}'\n", "f'\\N{BULLET} {x}'\n", "x = 0_0\n", "x = 00\n", "x = 0.5e-1_0\n", "x = .5\n", "x = ...\n",
    "lambda: (yield)\n", "a <> b\n", "a ->b\n", "a:=1\n", "x = '''unterminated", "x = 1\n\n\n", "\n", "",
    "if 1:\n" + " " * 4 * 3 + "pass\n", "x = '\\\n'\n", "f'a {x\n}'\n", "f'{x:\n}'\n", "x = 'é'\n", "été = 1\n", "x = ①\n",
]
for src in cases:
    for extra in (True, False):
        out = []
        try:
            it = _tokenize.TokenizerIter(io.StringIO(src).readline, extra_tokens=extra)
            for t in it:
                out.append(t)
            res = "ok"
        except Exception as e:
            res = "%s %r %r" % (type(e).__name__, e.args, getattr(e, "offset", None))
        print(repr(src)[:40], extra, res, out[-3:])
print([t for t in tokenize.generate_tokens(io.StringIO("x = 'a\\\nb'\n").readline)])
try:
    list(tokenize.generate_tokens(io.StringIO("x = (1,\n").readline))
except Exception as e:
    print(type(e).__name__, e.args)
for bad in (lambda: _tokenize.TokenizerIter(), lambda: _tokenize.TokenizerIter(1), lambda: _tokenize.TokenizerIter(1, extra_tokens=True, encoding=1),
            lambda: _tokenize.TokenizerIter(1, extra_tokens=True, encoding="a\0b"), lambda: _tokenize.TokenizerIter(1, 2, extra_tokens=1),
            lambda: next(_tokenize.TokenizerIter(lambda: 1, extra_tokens=True)), lambda: next(_tokenize.TokenizerIter(lambda: "x", extra_tokens=True, encoding="utf-8")),
            lambda: next(_tokenize.TokenizerIter(lambda: b"\xff = 1\n", extra_tokens=True, encoding="utf-8")), lambda: type("x", (_tokenize.TokenizerIter,), {}),
            lambda: list(_tokenize.TokenizerIter(iter([b"x = 1\n", b"y"]).__next__, extra_tokens=False, encoding="latin-1"))):
    try:
        print(bad())
    except Exception as e:
        print(type(e).__name__, e)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
