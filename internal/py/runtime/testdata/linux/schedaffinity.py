import os
a = os.sched_getaffinity(0)
print(type(a).__name__, len(a) == os.cpu_count() or len(a) > 0, a == os.sched_getaffinity(os.getpid()))
os.sched_setaffinity(0, a)
print(os.sched_getaffinity(0) == a)
for f in (lambda: os.sched_setaffinity(0, [-1]), lambda: os.sched_setaffinity(0, ["a"]), lambda: os.sched_setaffinity(0, [2**40]), lambda: os.sched_setaffinity(0, []), lambda: os.sched_getaffinity(999999), lambda: os.sched_setaffinity(0, 5)):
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
