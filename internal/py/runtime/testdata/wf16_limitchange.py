import sys

def rec(n, f):
    if n == 0:
        return f()
    return rec(n - 1, f) + 1

def lower():
    sys.setrecursionlimit(sys.getrecursionlimit())
    return 0

print(rec(50, lower))

def deeper_after_lowering(n, trigger):
    if n == trigger:
        sys.setrecursionlimit(depth_now() + 40)
    if n == 0:
        return 0
    return deeper_after_lowering(n - 1, trigger) + 1

def depth_now():
    f = sys._getframe()
    d = 0
    while f:
        d += 1
        f = f.f_back
    return d

try:
    deeper_after_lowering(300, 250)
    print("no error")
except RecursionError:
    print("RecursionError after lowering mid-chain")
sys.setrecursionlimit(1000)
print(deeper_after_lowering(100, -1))

def raise_after_limit_restore(n):
    old = sys.getrecursionlimit()
    sys.setrecursionlimit(depth_now() + 20)
    try:
        return rec(100, lambda: 1)
    except RecursionError:
        return "RE"
    finally:
        sys.setrecursionlimit(old)
print(raise_after_limit_restore(0))
print(rec(200, lambda: 7))

def raise_limit_midway(n):
    if n == 0:
        sys.setrecursionlimit(5000)
        return rec(1500, lambda: 1)
    return raise_limit_midway(n - 1) + 1
sys.setrecursionlimit(400)
print(raise_limit_midway(100))
sys.setrecursionlimit(1000)

def depth_exact():
    sys.setrecursionlimit(depth_now() + 10)
    def r(n):
        return r(n + 1)
    try:
        r(0)
    except RecursionError:
        return "RE"
    finally:
        sys.setrecursionlimit(1000)
print(depth_exact())

def after_re_still_native_ok():
    out = []
    for _ in range(3):
        try:
            rec(5000, lambda: 0)
        except RecursionError:
            out.append(rec(20, lambda: 1))
    return out
print(after_re_still_native_ok())

def in_except_handler():
    try:
        rec(5000, lambda: 0)
    except RecursionError:
        return rec(100, lambda: 2)
print(in_except_handler())

import threading
def thread_limits():
    res = []
    def t():
        sys.setrecursionlimit(300)
        try:
            rec(1000, lambda: 0)
        except RecursionError:
            res.append("t-RE")
    th = threading.Thread(target=t)
    th.start(); th.join()
    res.append(rec(200, lambda: 3))
    return res
print(thread_limits())
