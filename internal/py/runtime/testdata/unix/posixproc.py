import os
print(os.getpgrp() == os.getpgid(0), os.getsid(0) == os.getsid(os.getpid()), type(os.getgroups()).__name__)
t = os.times()
print(type(t).__name__, type(t).__module__, len(t), t.user >= 0, t.elapsed > 0, t[4] == t.elapsed)
l = os.getloadavg()
print(type(l).__name__, len(l), all(isinstance(x, float) for x in l))
p = os.getpriority(os.PRIO_PROCESS, 0)
print(os.nice(0) == p, os.sched_yield(), hasattr(os, "times_result"), os.times_result.__name__)
os.setpriority(os.PRIO_PROCESS, 0, p)
if hasattr(os, "getrandom"):
    print(len(os.getrandom(16)), len(os.getrandom(5, os.GRND_NONBLOCK)))
else:
    print(16, 5)
for f in (lambda: os.getpgid(999999), lambda: os.getsid(999999), lambda: os.killpg(999999, 0), lambda: os.setpgid(999999, 1), lambda: os.tcgetpgrp(9999), lambda: os.getpriority(99, 0), lambda: os.getpgid("x")):
    try:
        print(f())
    except Exception as e:
        print(type(e).__name__, e)

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
