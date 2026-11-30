import os, time
# The clock constants and pthread_getcpuclockid differ by platform, as in CPython.
print(sorted(n for n in dir(time) if not n.startswith(('__', 'CLOCK_')) and n != 'pthread_getcpuclockid'))
for tz in ["EST+05EDT,M3.2.0,M11.1.0", "UTC", "America/Chicago", "AEST-10AEDT,M10.1.0,M4.1.0/3", "garbage", "", "<+0330>-3:30", "Asia/Kolkata", ":Europe/Paris"]:
    os.environ['TZ'] = tz
    time.tzset()
    lt = time.localtime(1700000000)
    print(repr(tz), time.timezone, time.altzone, time.daylight, time.tzname, lt, lt.tm_zone, lt.tm_gmtoff,
          time.mktime(lt), time.strftime('%c %Z %z', lt), time.localtime(1690000000).tm_isdst)
os.environ['TZ'] = "EST+05EDT,M3.2.0,M11.1.0"
time.tzset()
t = (2023, 7, 1, 12, 0, 0, 5, 182, 1)
print(repr(time.strftime('%Z|%z|%s', t)), repr(time.strftime('%Z|%z', (2023, 1, 1, 0, 0, 0, 6, 1, 0))),
      repr(time.strftime('%Z|%z', (2023, 1, 1, 0, 0, 0, 6, 1, -1))))
print(time.strftime('%Y|%C|%G|%y|%F|%D', (999, 1, 1, 0, 0, 0, 0, 1, 0)), time.strftime('%Y|%F', (-5, 1, 1, 0, 0, 0, 0, 1, 0)))
print(time.mktime((2023, 7, 1, 12, 0, 0, 0, 0, 0)), time.mktime((2023, 7, 1, 12, 0, 0, 0, 0, 1)),
      time.mktime((2023, 7, 1, 12, 0, 0, 0, 0, -1)), time.mktime((2023, 1, 1, 12, 0, 0, 0, 0, 1)),
      time.mktime((2023, 14, 40, 30, 70, 80, 0, 0, -1)))
print(time.asctime((2023, 1, 1, 0, 0, 0, -1, 1, 0)), time.ctime(0), time.asctime(time.gmtime(10**9)))
for bad in [(2023, 13, 1, 0, 0, 0, 0, 1, 0), (2023, 1, 32, 0, 0, 0, 0, 1, 0), (2023, 1, 1, 24, 0, 0, 0, 1, 0),
            (2023, 1, 1, 0, 60, 0, 0, 1, 0), (2023, 1, 1, 0, 0, 62, 0, 1, 0), (2023, 1, 1, 0, 0, 0, -2, 1, 0),
            (2023, 1, 1, 0, 0, 0, 0, 367, 0)]:
    try:
        time.strftime('%Y', bad)
    except Exception as e:
        print(type(e).__name__, e)
for bad in [(1, 2), 5, (2023, 1, 1, 0, 0, 0, 0, 1, 0.5), '123456789', (2**40, 1, 1, 0, 0, 0, 0, 1, 0)]:
    try:
        time.mktime(bad)
    except Exception as e:
        print(type(e).__name__, e)
print(time.strftime('%10a|%-10a|%010d|%_5m|%^B|%#Z|%#p|%-y|%3j|%-j|%E|%O|%Q|%%|%n|%t|%P|%k|%l|%e|%u|%w|%U|%W|%V|%G|%g|%h|%r|%R|%T|%x|%X|%D|%I|%p|%', (2023, 2, 3, 4, 5, 6, 4, 34, 0)))
for d in range(1, 15):
    print(time.strftime('%a %j %U %W %V %G %u %w', (2021, 1, d, 0, 0, 0, (d + 3) % 7, d, 0)), end=' / ')
print()
print(time.gmtime(0), time.gmtime(0).tm_zone, time.gmtime(-86400 * 365.25 * 3)[:6], time.gmtime(1.9)[5], time.gmtime(-1.5)[5])
st = time.struct_time((1, 2, 3, 4, 5, 6, 7, 8, 9))
print(st, st.tm_zone, time.struct_time((1, 2, 3, 4, 5, 6, 7, 8, 9, 'Z', 5)).tm_gmtoff, st.n_fields, st.n_sequence_fields, st.n_unnamed_fields)
try:
    time.struct_time((1, 2))
except TypeError as e:
    print(e)
print(time.strptime('2023-11-14 22:13:20', '%Y-%m-%d %H:%M:%S')[:8], type(time.strptime('1 2 2000', '%d %m %Y')).__name__)
for clk in ('time', 'monotonic', 'perf_counter', 'process_time', 'thread_time'):
    i = time.get_clock_info(clk)
    print(clk, i.monotonic, i.adjustable, i.resolution)
a, b = time.monotonic(), time.monotonic()
print(b >= a, isinstance(time.time_ns(), int), time.perf_counter_ns() >= 0, time.process_time() >= 0, time.thread_time() >= 0)
print(abs(time.clock_gettime(time.CLOCK_REALTIME) - time.time()) < 1, time.clock_getres(time.CLOCK_MONOTONIC))
try:
    time.clock_settime(time.CLOCK_REALTIME, 0)
except PermissionError as e:
    print(type(e).__name__, e.errno)
for bad in (-1, float('nan'), 'x'):
    try:
        time.sleep(bad)
    except Exception as e:
        print(type(e).__name__, e)
time.sleep(0)
try:
    time.get_clock_info('nope')
except ValueError as e:
    print(e)


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
