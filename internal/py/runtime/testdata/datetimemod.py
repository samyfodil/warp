def mix17(n):
    t = 0
    for i in range(n):
        t += i * 59 % 43
    return t


print(mix17(83))

import time
from datetime import date, datetime, timedelta, timezone, time as dtime, tzinfo, MINYEAR, MAXYEAR, UTC

d = date(2024, 2, 29)
print(d, repr(d), d.weekday(), d.isoweekday(), d.isoformat(), d + timedelta(days=1), d.toordinal(), d.replace(year=2023, day=28))
print(d.strftime('%A %d %B %Y, day %j, week %U/%W, %a %b %y'), f'{d:%Y/%m/%d}', date.fromordinal(1), date.min, date.max)
print(tuple(d.isocalendar()), date.fromisocalendar(2024, 9, 4), d.timetuple())
td = timedelta(days=1, hours=3, minutes=4, seconds=5.5)
print(td, repr(td), td.total_seconds(), td * 2, -td, td // timedelta(hours=1), td / 2, td % timedelta(hours=5), abs(-td))
print(timedelta(microseconds=-1), timedelta(weeks=3), timedelta(0), bool(timedelta(0)), timedelta.max, timedelta.resolution)
print(divmod(timedelta(hours=25), timedelta(days=1)), timedelta(hours=1) < timedelta(hours=2), timedelta(seconds=1.0000006))
dt = datetime(2024, 3, 1, 12, 30, 45, 123456)
print(dt, repr(dt), dt.isoformat(), dt.isoformat(sep=' ', timespec='milliseconds'), dt - datetime(2024, 1, 1), dt.date(), dt.time())
print(dt.strftime('%Y-%m-%d %H:%M:%S.%f %I %p %c'), dt.timetuple()[:6], dt.weekday(), dt.replace(microsecond=0))
est = timezone(timedelta(hours=-5), 'EST')
a = dt.replace(tzinfo=est)
print(a, a.astimezone(timezone.utc), timezone.utc, a.utcoffset(), a.tzname(), a.dst(), repr(est), str(timezone(timedelta(hours=5, minutes=30))))
print(a.timestamp(), datetime.fromtimestamp(0, UTC), datetime.fromtimestamp(1700000000.5, timezone.utc), a.strftime('%z %Z'))
print(datetime.fromisoformat('2024-03-01T12:30:45+02:00'), date.fromisoformat('2024-03-01'), datetime.fromisoformat('2024-03-01 10:00:00.250'))
print(dtime.fromisoformat('10:20:30.5'), dtime(10, 20, 30).isoformat(), dtime(1, 2, 3, 4, tzinfo=est), dtime.min, dtime.max)
print(datetime.strptime('2024-03-01 10:20', '%Y-%m-%d %H:%M'), datetime.strptime('Mar 5 2023 1:02PM', '%b %d %Y %I:%M%p'))
print(datetime.strptime('2024-03-01T10:20:30.5+0530', '%Y-%m-%dT%H:%M:%S.%f%z'), datetime.strptime('15/07/99', '%d/%m/%y'))
print(datetime.strptime('2024 10 3', '%Y %W %w'), datetime.strptime('2024-W09-4', '%G-W%V-%u'), datetime.strptime('100', '%j'))
for bad in [('2024-13-01', '%Y-%m-%d'), ('2024-01-01 extra', '%Y-%m-%d'), ('x', '%Q')]:
    try:
        datetime.strptime(*bad)
    except ValueError as e:
        print('ValueError', e)
print(hash(d) == hash(date(2024, 2, 29)), d < date(2025, 1, 1), dt > datetime(2024, 1, 1), dt == dt.replace(), sorted([d, date(2000, 1, 1)]))
print(datetime.combine(d, dtime(5, 6)), MINYEAR, MAXYEAR, date(2024, 1, 31) + timedelta(days=30), (date(2024, 3, 1) - date(2023, 3, 1)).days)
try:
    date(2023, 2, 29)
except ValueError as e:
    print(e)
try:
    datetime(2024, 1, 1) - a
except TypeError as e:
    print(e)
class Fixed(tzinfo):
    def utcoffset(self, dt):
        return timedelta(hours=1)
    def dst(self, dt):
        return timedelta(0)
    def tzname(self, dt):
        return 'FIX'
f = datetime(2024, 6, 1, 12, tzinfo=Fixed())
print(f, f.astimezone(UTC), f.tzname(), f.utctimetuple()[:6])

g = time.gmtime(1700000000)
print(g, g.tm_year, g.tm_yday, g.tm_zone, g.tm_gmtoff, tuple(g))
print(time.strftime('%Y-%m-%d %H:%M:%S %a %A %b %B %j %U %W %w %u %V %G %y %e %C %D %F %T %R %I %p %%', g))
print(time.asctime(g), time.strftime('%c|%x|%X', g), time.struct_time((2020, 1, 2, 3, 4, 5, 3, 2, 0)))
try:
    before = time.gmtime(-86400)[:3]
except OSError as e:
    # Windows' C runtime has no time before the epoch.
    before = (type(e).__name__, e.errno)
print(time.strptime('2023-11-14 22:13:20', '%Y-%m-%d %H:%M:%S')[:8], time.gmtime(0)[:6], before)
print(type(time.time()), time.time_ns() > 0, time.monotonic() <= time.monotonic(), time.localtime().tm_year > 2000, abs(time.mktime(time.localtime(1e9)) - 1e9) < 1)
try:
    time.strftime('%Y', (2020, 13, 1, 0, 0, 0, 0, 1, 0))
except ValueError as e:
    print(e)
