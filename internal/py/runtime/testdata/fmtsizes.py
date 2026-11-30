# Widths and precisions past what a result can hold: CPython's parse limits (get_integer,
# unicode_format_arg_parse, _PyBytes_FormatEx, _PyUnicode_FormatLong, format_float_internal) and a
# MemoryError where its allocation fails, never a host allocation; the exact digits of a float past
# strconv's bound; zero padding with grouping; strftime's buffer bound.
import hashlib
import time

cases = r'''format(1.5, '.99999999999f')
format(1.5, '.2147483648g')
format('ab', '.99999999999')
format('x', '99999999999')
format(1j, '99999999999')
format(1j, '1'*30)
format(1j, '.2147483648')
format(10**30, '99999999999')
format(1.5, '99999999999')
format(10, '9223372036854775808')
format(10, '.99999999999')
format(0, '1'*10000 + 'd')
format(0, '.' + '1'*10000 + 'd')
'%99999999999999999999d' % 1
'%9999999999999d' % 1
'%.99999999999999999999f' % 1.0
'%.2147483648f' % 1.0
'%.2147483645d' % 1
'%*d' % (10**13, 1)
'%*d' % (10**20, 1)
'%.*f' % (10**11, 1.0)
'%*d' % (True, 1)
'%*d' % (2.0, 1)
'%.*d' % (-5, 1)
'%*d' % (-3, 1)
'%*d' % (-1, 1)
'%99999999999999s' % 'x'
'{:99999999999999}'.format('x')
'{0:{1}}'.format('x', 10**14)
b'%99999999999999d' % 1
b'%9999999999999999999999d' % 1
b'%.9999999999999999999999d' % 1
b'%*d' % (10**14, 1)
b'%.2147483645d' % 1
b'%.2147483648f' % 1.0
b'a\tb'.expandtabs(10**11)
b'a\tb'.expandtabs('x')
b'x'.ljust(10**14)
time.strftime('%99999999999Y', time.gmtime(0))
time.strftime('%99999999999999999999Y', time.gmtime(0))
len(time.strftime('%2000Y', time.gmtime(0)))
time.strftime('%3000Y', time.gmtime(0))
len(time.strftime('%1000Y%1000Y', time.gmtime(0)))
format(1, '010,d')
format(1, '05,d')
format(-1, '09_x')
format(1.5, '012,.2f')
format(1234.5, '015,.3f')
'%.5d' % -42
b'%#.6x' % 255'''.splitlines()
for c in cases:
    try:
        print(c, '->', repr(eval(c)))
    except Exception as e:
        print(c, '->', type(e).__name__, e)

# Past maxExact (1100) the digits are zeros; at and around it they are exact.
for f, spec in [(1.5, '.1100f'), (1.5, '.1101f'), (5e-324, '.1100f'), (5e-324, '.1200f'), (5e-324, '.1200e'),
                (1/3, '.1200e'), (1/3, '#.1200g'), (1/3, '.1200g'), (1e300, '.1200g'), (1e300, '.1200f'),
                (0.1, '.1200%'), (0.0, '#.1200g'), (2**-1074, '.1074e'), (2**-1074, '.1080f')]:
    s = format(f, spec)
    print(spec, len(s), hashlib.sha256(s.encode()).hexdigest()[:16], s[:30])
print(hashlib.sha256(('%.1500e' % (1/7)).encode()).hexdigest()[:16])
print(hashlib.sha256(('%.1500f' % (1/7)).encode()).hexdigest()[:16])
print(hashlib.sha256(b'%.1500f' % (1/7)).hexdigest()[:16])


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
