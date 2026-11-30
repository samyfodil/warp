import resource as R, os, subprocess, sys
def err(f, *a, **k):
    try:
        return f(*a, **k)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)
print(sorted(n for n in dir(R) if not n.startswith("__") and n not in ("prlimit", "RUSAGE_THREAD") and not n.startswith("RLIMIT_")))
ru = R.getrusage(R.RUSAGE_SELF)
print(type(ru).__name__, len(ru), ru.ru_utime >= 0, isinstance(ru.ru_maxrss, int), R.struct_rusage.n_fields, R.struct_rusage.n_sequence_fields)
print(err(R.getrusage, 99), err(R.getrlimit, -1), err(R.getrlimit, 99), err(R.getrlimit, "x"))
soft, hard = R.getrlimit(R.RLIMIT_NOFILE)
print(soft > 0, hard >= soft or hard == R.RLIM_INFINITY)
R.setrlimit(R.RLIMIT_CORE, R.getrlimit(R.RLIMIT_CORE))
print(err(R.setrlimit, R.RLIMIT_NOFILE, (1, 2, 3)), err(R.setrlimit, R.RLIMIT_NOFILE, 5), err(R.setrlimit, R.RLIMIT_NOFILE, (2, 1)), err(R.setrlimit, R.RLIMIT_NOFILE, (1 << 70, 1)))
print(R.getpagesize() in (4096, 16384), R.RLIM_INFINITY in (-1, 2**63 - 1), R.RUSAGE_SELF, R.RUSAGE_CHILDREN, R.RLIMIT_CPU, R.RLIMIT_FSIZE)
print("prlimit", R.prlimit(0, R.RLIMIT_NOFILE) == (soft, hard) if hasattr(R, "prlimit") else True)
p = subprocess.Popen(["true"])
pid, st, ru = os.wait4(p.pid, 0)
print(pid == p.pid, st, type(ru).__name__)
p2 = subprocess.Popen(["sleep", "0.1"])
print(os.wait3(os.WNOHANG)[:2], err(os.wait4, p2.pid), err(os.waitpid, 1), err(os.wait, 1))
print(os.wait3(0)[0] == p2.pid)
p2.returncode = 0
print(err(os.wait3, 0))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
