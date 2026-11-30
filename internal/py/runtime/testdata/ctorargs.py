# The builtin types' constructors check their argument counts with CPython's messages:
# _PyArg_CheckPositional's "expected", PyArg_ParseTuple's "takes", clinic's "missing required".
for c in ['list(1,2)','tuple(1,2)','set(1,2)','frozenset(1,2)','dict(1,2)','bytearray(1,2,3,4)','str(1,2,3,4)',
          'bytes(1,2,3,4)','int(1,2,3)','float(1,2)','complex(1,2,3)','bool(1,2)','range()','range(1,2,3,4)',
          'slice()','slice(1,2,3,4)','memoryview()','object(1)','type(1,2)','enumerate()','reversed()',
          'reversed(1,2)','filter(1)','map(1)','super(1,2,3)','property(1,2,3,4,5)','staticmethod()',
          'classmethod()','iter()','iter(1,2,3)','next()','len()','len(1,2)','abs()','divmod(1)','pow(1)',
          'round()','sorted()','min()','max()','sum()','any()','all()','hash()','id()','repr()','ascii()',
          'chr()','ord()','bin()','oct()','hex()','callable()','format()','getattr(1)','setattr(1,2)',
          'delattr(1)','hasattr(1)','isinstance(1)','issubclass(1)','vars(1,2)','dir(1,2)','globals(1)',
          'locals(1)','compile()','exec()','eval()','open()','input(1,2)','breakpoint']:
    try:
        eval(c)
        print(c, 'ok')
    except Exception as e:
        print(c, '->', type(e).__name__, e)
for c in ['enumerate(1,2,3)', 'enumerate(iterable=[1], start=2, x=1)', 'enumerate(start=2)',
          'enumerate([1], iterable=[2])', 'list(enumerate(iterable=[5], start=3))',
          'list(enumerate(start=3, iterable=[5]))', 'list(enumerate([5], start=3))', 'enumerate(start=3, x=[5])',
          'enumerate(x=[5])', 'super()', 'super(x=1)', 'super(int, 1, 2)']:
    try:
        print(c, '->', eval(c))
    except Exception as e:
        print(c, '->', type(e).__name__, e)
for c in ['dict(a=1)', 'dict({1: 2}, a=1)', 'dict([], [], a=1)', 'sorted([3, 1, 2], key=lambda x: -x, reverse=True)',
          'sorted([1], foo=1)', 'list(x=1)', 'set(x=1)', 'range(1, x=1)', 'float(x=1)', 'len(x=1)', 'abs(x=1)']:
    try:
        print(c, '->', eval(c))
    except Exception as e:
        print(c, '->', type(e).__name__, e)
def f():
    return super()
try:
    f()
except Exception as e:
    print(type(e).__name__, e)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
