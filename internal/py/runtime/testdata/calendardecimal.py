def mix22(n):
    t = 0
    for i in range(n):
        t += i * 79 % 67
    return t


print(mix22(107))

import calendar, decimal, contextvars, locale
from decimal import Decimal as D, getcontext, localcontext, ROUND_HALF_UP
print(calendar.month(2024, 2))
print(calendar.isleap(2024), calendar.monthrange(2024, 2), calendar.weekday(2024, 2, 29), calendar.leapdays(2000, 2025))
print(calendar.MONDAY, repr(calendar.FEBRUARY), list(calendar.day_abbr)[:3], calendar.month_name[3])
print(calendar.TextCalendar(calendar.SUNDAY).formatmonth(2023, 12))
print(calendar.Calendar().monthdayscalendar(2024, 1)[0], calendar.timegm((2024, 1, 1, 0, 0, 0)))
print(D('1.1') + D('2.2'), D(1) / D(7), D('10.5').quantize(D('1'), rounding=ROUND_HALF_UP), D('0.1') * 3 == D('0.3'))
with localcontext() as ctx:
    ctx.prec = 5
    print(D(1) / D(3), ctx.prec, sorted(t.__name__ for t, v in ctx.traps.items() if v))
print(D('123.456').as_tuple(), D(2).sqrt(), D('1e3').normalize(), str(D('-0')), repr(D('3.14')), f"{D('1234.5'):,.2f}")
try:
    D(1) / D(0)
except decimal.DivisionByZero as e:
    print(type(e).__name__)
print(D(0.1), D('NaN').is_nan(), D('Infinity') > 10**100, int(D('7.9')), float(D('2.5')), round(D('2.675'), 2))
v = contextvars.ContextVar('v', default=1)
t = v.set(5)
print(v.get(), contextvars.copy_context().run(lambda: v.get()))
v.reset(t)
print(v.get(), locale.localeconv()['decimal_point'])

class S:
    def __getitem__(self, i):
        if i >= 3: raise IndexError(i)
        return i * 10
class L(S):
    def __len__(self): return 3
print(list(S()), list(L()), [x for x in L()], tuple(L()))
import calendar
d = calendar.day_abbr
print(len(d), d[0], type(d).__mro__)
