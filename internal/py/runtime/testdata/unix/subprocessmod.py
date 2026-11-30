import subprocess, os, sys, selectors, select
def err(f, *a, **k):
    try:
        return f(*a, **k)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)
r = subprocess.run(["echo", "hi", "there"], capture_output=True)
print(r.returncode, r.stdout, r.stderr)
print(subprocess.check_output(["sh", "-c", "echo out; echo err >&2"], stderr=subprocess.STDOUT))
print(subprocess.run("exit 3", shell=True).returncode)
print(err(subprocess.check_call, ["false"]))
print(err(subprocess.run, ["/nonexistent/prog"]))
print(err(subprocess.run, ["ls"], cwd="/nonexistent/dir"))
p = subprocess.Popen(["cat"], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
out, e = p.communicate(b"hello cat\n")
print(out, e, p.returncode, p.pid > 0)
print(subprocess.run(["sh", "-c", "echo $FOO"], env={"FOO": "bar", "PATH": os.environ["PATH"]}, capture_output=True, text=True).stdout)
print(subprocess.run(["pwd"], cwd="/tmp", capture_output=True, text=True).stdout.strip() == os.path.realpath("/tmp"))
print(err(subprocess.run, ["sleep", "5"], timeout=0.3)[:45])
p = subprocess.Popen(["sleep", "10"]); p.terminate(); print(p.wait())
print(subprocess.getoutput("echo $((1+2))"), subprocess.getstatusoutput("exit 2"))
print(hasattr(select, "poll"))
rfd, wfd = os.pipe()
print(select.select([rfd], [wfd], [], 0)[1] == [wfd], select.select([rfd], [], [], 0.05))
os.write(wfd, b"x")
pl = select.poll(); pl.register(rfd, select.POLLIN); print(pl.poll(0), err(pl.modify, 99, 1), err(pl.unregister, 99))
os.set_blocking(wfd, False)
try:
    while True:
        os.write(wfd, b"x" * 4096)
except BlockingIOError:
    pass
print(select.select([], [wfd], [], 0)[1] == [])
os.close(rfd)
print(select.select([], [wfd], [], 5)[1] == [wfd], err(os.write, wfd, b"x"))
os.close(wfd)
saved, subprocess._PopenSelector = subprocess._PopenSelector, selectors.SelectSelector
p = subprocess.Popen(["true"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
print(p.communicate(b"x" * 2**20), p.returncode)
subprocess._PopenSelector = saved
print(os.waitstatus_to_exitcode(3 << 8), os.WIFEXITED(0), os.WEXITSTATUS(256), err(os.waitstatus_to_exitcode, 0x7f))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
