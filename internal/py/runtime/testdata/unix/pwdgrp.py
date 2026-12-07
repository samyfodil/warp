import grp
import os
import os.path
import pwd

r = pwd.getpwnam("root")
print(r.pw_name, r.pw_uid, r[0], len(r), type(r).__name__, type(r).__module__, r.pw_dir == os.path.expanduser("~root"))
everyone = pwd.getpwall()
# A uid can have several entries, and getpwuid answers one of them (CPython's test_pwd checks it so). A
# macOS runner's directory service answered getpwuid(0) with an entry equal to none of getpwall's for 0
# in one process of several, so the entry's name and ids are what is compared.
ids = lambda p: (p.pw_name, p.pw_uid, p.pw_gid)
print(ids(pwd.getpwuid(0)) in [ids(p) for p in everyone if p.pw_uid == 0], pwd.getpwuid(os.getuid()).pw_uid == os.getuid())
print(r in everyone, all(type(p).__name__ == "struct_passwd" for p in everyone))
g = grp.getgrgid(0)
print(g.gr_gid, type(g.gr_mem).__name__, grp.getgrnam(g.gr_name) == g, type(g).__name__, g in grp.getgrall())
print(repr(r).startswith("pwd.struct_passwd(pw_name='root', pw_passwd="))
for f in (lambda: pwd.getpwnam("nosuchuser_x"), lambda: pwd.getpwuid(4000000), lambda: pwd.getpwuid(2**40), lambda: pwd.getpwuid(-5),
          lambda: pwd.getpwuid("x"), lambda: pwd.getpwnam(b"root"), lambda: pwd.getpwnam("a\0b"), lambda: grp.getgrgid(4000000),
          lambda: grp.getgrgid(2**70), lambda: grp.getgrnam("nosuchgroup_y"), lambda: grp.getgrgid(1.5)):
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
