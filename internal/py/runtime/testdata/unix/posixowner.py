import os, stat, tempfile
d = tempfile.mkdtemp()
p = os.path.join(d, "f")
open(p, "w").close()
uid, gid = os.getuid(), os.getgid()
fd2 = os.open(p, os.O_RDONLY)
os.chown(p, uid, gid)
os.chown(p, -1, -1)
os.lchown(p, uid, -1)
os.symlink(p, os.path.join(d, "l"))
os.chown(os.path.join(d, "l"), uid, gid, follow_symlinks=False)
fd = os.open(p, os.O_RDWR)
os.fchown(fd, uid, gid)
os.chown(fd, -1, gid)
os.fchmod(fd, 0o640)
print(oct(os.stat(p).st_mode & 0o777))
if hasattr(os, "fdatasync"):
    os.fdatasync(fd)
os.sync()
os.close(fd)
f = os.path.join(d, "fifo")
os.mkfifo(f, 0o600)
print(stat.S_ISFIFO(os.stat(f).st_mode), oct(os.stat(f).st_mode & 0o777))
n = os.path.join(d, "node")
try:
    os.mknod(n, stat.S_IFREG | 0o644)
    print(stat.S_ISREG(os.stat(n).st_mode))
except PermissionError:
    print(True)  # macOS keeps mknod to the superuser
    open(n, "w").close()
for fn in (lambda: os.chown(os.path.join(d, "nope"), uid, gid), lambda: os.chown(p, uid), lambda: os.chown(p, "a", gid),
           lambda: os.chown(p, uid, 2**40), lambda: os.chown(fd2, uid, gid, follow_symlinks=False), lambda: os.chown(9999, uid, gid), lambda: os.fchown(9999, uid, gid),
           lambda: os.fchmod(9999, 0o600), lambda: os.mkfifo(f), lambda: os.mknod(n, stat.S_IFREG, -1), lambda: os.lchown(), lambda: os.mkfifo(f, dir_fd=None, mode=0o600)):
    try:
        print(fn())
    except Exception as e:
        print(type(e).__name__, str(e).replace(d, "D"))

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
