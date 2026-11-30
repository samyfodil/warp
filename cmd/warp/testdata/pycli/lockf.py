# os.lockf against a lock another process holds: F_TEST and F_TLOCK fail (EACCES with glibc,
# EAGAIN with the BSD libc) until it lets go.
import os
import subprocess
import sys
import tempfile

d = tempfile.mkdtemp()
fd = os.open(d + "/f", os.O_RDWR | os.O_CREAT)
child = subprocess.Popen([sys.executable, "-c", "import os, sys\nfd = os.open(sys.argv[1], os.O_RDWR)\nos.lockf(fd, os.F_LOCK, 0)\nprint('locked', flush=True)\nsys.stdin.read()\n", d + "/f"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
print(child.stdout.readline().strip())
for cmd in (os.F_TEST, os.F_TLOCK):
    try:
        os.lockf(fd, cmd, 0)
        print("no conflict")
    except OSError as e:
        print(type(e).__name__ in ("PermissionError", "BlockingIOError"))
child.stdin.close()
child.wait()
print(os.lockf(fd, os.F_TEST, 0))
os.close(fd)
os.unlink(d + "/f")
os.rmdir(d)
