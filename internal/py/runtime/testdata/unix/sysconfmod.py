import os, sys
print(sorted(os.sysconf_names) == sorted(os.sysconf_names), type(os.sysconf_names), len(os.confstr_names) > 0)
print(os.sysconf("SC_PAGESIZE") == os.sysconf(os.sysconf_names["SC_PAGESIZE"]) > 0)
print(os.sysconf("SC_IOV_MAX"), os.sysconf("SC_CLK_TCK"), os.sysconf("SC_NPROCESSORS_ONLN") == os.cpu_count())
print("/bin" in os.confstr("CS_PATH").split(":"))
print(os.pathconf("/", "PC_PATH_MAX") > 0, os.pathconf("/", os.pathconf_names["PC_NAME_MAX"]))
fd = os.open("/", os.O_RDONLY)
print(os.fpathconf(fd, "PC_NAME_MAX") == os.pathconf("/", "PC_NAME_MAX"), os.pathconf(fd, "PC_NAME_MAX") == os.fpathconf(fd, "PC_NAME_MAX"))
class F:
    def fileno(self): return fd
print(os.fpathconf(F(), "PC_PIPE_BUF") > 0)
os.close(fd)
for args in [(os.sysconf, "NOPE"), (os.sysconf, 1.5), (os.sysconf, 2**40), (os.confstr, "NOPE"), (os.pathconf, "/", "NOPE"), (os.pathconf, "/nonexistent/x", "PC_NAME_MAX"), (os.fpathconf, 999, "PC_NAME_MAX")]:
    try:
        print(args[0](*args[1:]))
    except Exception as e:
        print(type(e).__name__, e)
try:
    os.sysconf(99999)
except OSError as e:
    print("sysconf", e.errno)
try:
    os.confstr(99999)
except OSError as e:
    print("confstr", e.errno)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
