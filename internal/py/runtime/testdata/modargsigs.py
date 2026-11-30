# Every C module function warp implements checks its arguments as CPython's parser for it does
# (gen/pysigs): too few, too many, and keywords, with CPython's messages.
import _string, _weakref, binascii, cmath, gc, marshal, math, select, sys, time
import unicodedata, _codecs, _struct, _thread, _locale, atexit
cases = r'''math.degrees()
math.radians(1, 2)
math.isqrt()
math.copysign(1)
math.gcd
math.ldexp(1)
math.dist([1])
math.isclose(1)
math.isclose(1, 2, 3)
math.isclose(1, 2, rel_tol=0.5, foo=1)
math.factorial(x=3)
cmath.phase()
cmath.rect(1)
cmath.isclose(1)
time.sleep()
time.gmtime(1, 2)
time.time(1)
time.monotonic_ns(1)
time.strftime()
gc.collect(1, 2)
gc.isenabled(1)
sys.getrecursionlimit(1)
sys.setrecursionlimit()
sys.intern()
sys.exit(1, 2)
binascii.crc32()
binascii.hexlify()
binascii.b2a_base64(b'', True)
_struct.calcsize()
unicodedata.name()
unicodedata.lookup('A', 1)
marshal.dumps()
marshal.loads(b'', 1)
select.select([])
_codecs.lookup()
_codecs.encode()
_weakref.getweakrefcount()
_string.formatter_parser()
_thread.allocate_lock(1)
_thread.get_ident(1)
_locale.setlocale()
atexit._clear(1)
atexit.unregister()'''.splitlines()
for c in cases:
    try:
        print(c, '->', repr(eval(c))[:60])
    except Exception as e:
        print(c, '->', type(e).__name__, e)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
