import os
u, g = os.getuid(), os.getgid()
os.setuid(u)
os.setgid(g)
os.seteuid(u)
os.setegid(g)
os.setreuid(-1, -1)
os.setregid(g, g)
if hasattr(os, "getresuid"):
    r = os.getresuid()
    print(r == (u, u, u) or r[0] == u, len(os.getresgid()))
    os.setresuid(-1, -1, -1)
else:
    print(True, 3)
for f in (lambda: os.setuid(0) if u else (_ for _ in ()).throw(PermissionError(1, "Operation not permitted")), lambda: os.setgroups([0]) if u else (_ for _ in ()).throw(PermissionError(1, "Operation not permitted")),
          lambda: os.setuid("x"), lambda: os.setgroups(5), lambda: os.setgroups(["a"]), lambda: os.setgroups([1.5]), lambda: os.setgroups(range(100000)), lambda: os.seteuid(-1) if hasattr(os, "getresuid") else (_ for _ in ()).throw(OSError(22, "Invalid argument")), lambda: os.setreuid(2**40, 0)):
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
