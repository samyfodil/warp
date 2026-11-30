# path_t (posixmodule.c): dir_fd, follow_symlinks and a descriptor in place of a path for the
# path functions, the argument checks, the error names and the audit events; and the stdlib code
# they turn on (os.fwalk, shutil.rmtree's descriptor walk).
import os
import shutil
import sys
import tempfile

events = []
sys.addaudithook(lambda ev, a: events.append((ev, a)) if ev.startswith(("os.", "shutil.")) or ev == "open" else None)


def name(v):
    if isinstance(v, bytes):
        v = os.fsdecode(v)
    if isinstance(v, str):
        return os.path.relpath(v, d) if os.path.isabs(v) else v
    return v


def t(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, getattr(e, "errno", None) or e, name(getattr(e, "filename", None)), name(getattr(e, "filename2", None)))


d = os.path.realpath(tempfile.mkdtemp())
p = d + "/f"
with open(p, "w") as fh:
    fh.write("hello")
os.symlink("f", d + "/ln")
os.symlink("nope", d + "/dangling")
dfd = os.open(d, os.O_RDONLY)
fd = os.open(p, os.O_RDWR)

print("-- conversion")
t(lambda: os.stat("a\0b"))
t(lambda: os.stat(b"a\0b"))
t(lambda: os.rename(1, "b"))
t(lambda: os.rename("a", 1))
t(lambda: os.stat("x", dir_fd="a"))
t(lambda: os.stat("x", dir_fd=2 ** 40))
t(lambda: os.stat("x", dir_fd=-2 ** 40))
t(lambda: os.stat(3, dir_fd=4))
t(lambda: os.stat(None))
t(lambda: os.listdir(1.5))
t(lambda: os.listdir(2 ** 40))
t(lambda: os.stat(-1))
t(lambda: os.chdir(1.5))


class P:
    def __fspath__(self):
        return d + "/missing"


class Bad:
    def __fspath__(self):
        return 1


t(lambda: os.stat(P()))
t(lambda: os.stat(Bad()))

print("-- stat")
t(lambda: os.stat("f", dir_fd=dfd).st_size)
t(lambda: os.stat("ln", dir_fd=dfd).st_size)
t(lambda: os.stat("ln", dir_fd=dfd, follow_symlinks=False).st_size == len("f"))
t(lambda: os.lstat("ln", dir_fd=dfd).st_size == len("f"))
t(lambda: os.stat("nope", dir_fd=dfd))
t(lambda: os.stat("x", dir_fd=99))
t(lambda: os.stat("x", dir_fd=fd))
t(lambda: os.stat(p, dir_fd=fd).st_size)
t(lambda: os.stat("", dir_fd=dfd))
t(lambda: os.stat(dfd, follow_symlinks=False))
t(lambda: os.lstat(dfd))
t(lambda: os.stat(99))
t(lambda: os.fstat(99))

print("-- make, remove, rename, links")
t(lambda: os.mkdir("sub", dir_fd=dfd))
t(lambda: os.path.isdir(d + "/sub"))
t(lambda: os.mkdir("sub", dir_fd=dfd))
t(lambda: os.mkdir("x", 0o700, dir_fd=99))
t(lambda: os.mkdir("x", "a"))
t(lambda: os.mkdir(d + "/m", mode=0o700))
t(lambda: oct(os.stat(d + "/m").st_mode & 0o777))
with open(d + "/g0", "w") as fh:
    fh.write("x")
t(lambda: os.rename("g0", "g", src_dir_fd=dfd, dst_dir_fd=dfd))
t(lambda: os.replace("g", d + "/h", src_dir_fd=dfd))
t(lambda: os.rename("nope", "z", src_dir_fd=dfd, dst_dir_fd=dfd))
t(lambda: os.rename("a", "b", src_dir_fd="x"))
t(lambda: os.symlink("h", "hl", dir_fd=dfd))
t(lambda: os.readlink("hl", dir_fd=dfd))
t(lambda: os.readlink(b"hl", dir_fd=dfd))
t(lambda: os.readlink("h", dir_fd=dfd))
t(lambda: os.symlink("h", "hl", dir_fd=dfd))
t(lambda: os.unlink("hl", dir_fd=dfd))
t(lambda: os.remove("h", dir_fd=dfd))
t(lambda: os.rmdir("sub", dir_fd=dfd))
t(lambda: os.rmdir("m", dfd))
t(lambda: os.rmdir("nope", dir_fd=dfd))
t(lambda: os.remove(path="nope", dir_fd=dfd))
t(lambda: os.rmdir(d + "/m"))
t(lambda: os.link("f", "hard", src_dir_fd=dfd, dst_dir_fd=dfd))
t(lambda: os.stat(p).st_nlink)
t(lambda: os.link(d + "/ln", d + "/hl_nofollow", follow_symlinks=False))
t(lambda: os.path.islink(d + "/hl_nofollow"))
t(lambda: os.link("ln", "hl_at", src_dir_fd=dfd, dst_dir_fd=dfd))
t(lambda: os.path.islink(d + "/hl_at"))
t(lambda: os.link("nope", "x", src_dir_fd=dfd, dst_dir_fd=dfd))
t(lambda: os.link(p, d + "/hard"))
t(lambda: os.link("f", "y", src_dir_fd=99))
for n in ("hard", "hl_nofollow", "hl_at"):
    os.unlink(d + "/" + n)
t(lambda: os.mkfifo("fifo", dir_fd=dfd))
t(lambda: os.path.exists(d + "/fifo"))
t(lambda: os.mkfifo("fifo", dir_fd=dfd))
t(lambda: os.mkfifo("fifo", dir_fd=99))
os.unlink(d + "/fifo")

print("-- open")
ofd = os.open("f", os.O_RDONLY, dir_fd=dfd)
t(lambda: os.read(ofd, 5))
os.close(ofd)
t(lambda: os.open("nope", os.O_RDONLY, dir_fd=dfd))
t(lambda: os.open("f", os.O_RDONLY, dir_fd=99))
t(lambda: os.open("f", "r"))

print("-- listdir, scandir")
t(lambda: sorted(os.listdir(dfd)))
t(lambda: sorted(os.listdir(os.fsencode(d))))
t(lambda: os.listdir(99))
t(lambda: len(os.listdir(-1)) == len(os.listdir()))
t(lambda: os.listdir(fd))
with os.scandir(dfd) as it:
    for e in sorted(it, key=lambda e: e.name):
        print(e.name, e.path, e.is_dir(), e.is_file(), e.is_symlink(), e.stat().st_size if e.is_file() else "-", e.stat(follow_symlinks=False).st_mode >> 12)
for e in sorted(os.scandir(d), key=lambda e: e.name):
    print(e.name, os.path.basename(e.path), e.is_dir(), e.is_file(), e.is_symlink())
t(lambda: os.scandir(99))
t(lambda: os.scandir(fd))
t(lambda: os.scandir(1.5))

print("-- truncate, statvfs, pathconf")
t(lambda: os.truncate(p, 3))
t(lambda: os.stat(p).st_size)
t(lambda: os.truncate(p, 2 ** 70))
t(lambda: os.truncate(p, "1"))
t(lambda: os.truncate(p, -1))
t(lambda: os.truncate(d, 1))
t(lambda: os.truncate(d + "/nope", 1))
t(lambda: os.truncate(fd, 2))
t(lambda: os.stat(p).st_size)
t(lambda: os.ftruncate(fd, 1))
t(lambda: os.stat(p).st_size)
t(lambda: os.truncate(99, 1))
t(lambda: os.ftruncate(99, 1))
t(lambda: os.truncate(-1, 1))
rfd = os.open(p, os.O_RDONLY)
t(lambda: os.ftruncate(rfd, 0))
os.close(rfd)
r, w = os.pipe()
t(lambda: os.statvfs(p).f_bsize > 0)
t(lambda: os.statvfs(fd).f_bsize > 0)
t(lambda: os.fstatvfs(fd).f_bsize > 0)
t(lambda: os.statvfs(99))
t(lambda: os.fstatvfs(99))
t(lambda: os.statvfs(d + "/nope"))
t(lambda: os.pathconf(dfd, "PC_NAME_MAX") == os.pathconf(d, "PC_NAME_MAX"))
t(lambda: os.pathconf(99, "PC_NAME_MAX"))
t(lambda: os.pathconf(d + "/nope", "PC_NAME_MAX"))
t(lambda: os.pathconf(1.5, "PC_NAME_MAX"))
os.close(r)
os.close(w)

print("-- access, chmod, chown")
uid, gid = os.getuid(), os.getgid()
t(lambda: os.access("f", os.R_OK, dir_fd=dfd))
t(lambda: os.access("nope", os.R_OK, dir_fd=dfd))
t(lambda: os.access("dangling", os.F_OK, follow_symlinks=False, dir_fd=dfd))
t(lambda: os.access(d + "/dangling", os.F_OK))
t(lambda: os.access(p, os.W_OK, effective_ids=True))
t(lambda: os.access(p, "r"))
t(lambda: os.access("f", os.R_OK, dir_fd=99))
t(lambda: os.access(3, os.R_OK))
t(lambda: os.chmod("f", 0o600, dir_fd=dfd))
t(lambda: oct(os.stat(p).st_mode & 0o777))
t(lambda: os.chmod(fd, 0o604))
t(lambda: oct(os.stat(p).st_mode & 0o777))
t(lambda: os.chmod(fd, 0o604, follow_symlinks=False))
t(lambda: os.chmod(fd, 0o604, dir_fd=dfd))
t(lambda: os.chmod(99, 0o604))
t(lambda: os.chmod(-1, 0o604))
t(lambda: os.chmod(d + "/nope", 0o604))
t(lambda: os.fchmod(fd, 0o644))
t(lambda: oct(os.stat(p).st_mode & 0o777))
t(lambda: os.chown("f", uid, gid, dir_fd=dfd))
t(lambda: os.chown("ln", -1, gid, dir_fd=dfd, follow_symlinks=False))
t(lambda: os.chown(fd, uid, -1))
t(lambda: os.chown(fd, uid, -1, follow_symlinks=False))
t(lambda: os.chown(fd, uid, -1, dir_fd=dfd))
t(lambda: os.chown("nope", uid, gid, dir_fd=dfd))
t(lambda: os.lchown(d + "/ln", uid, gid))
t(lambda: os.fchown(fd, -1, -1))


def times(path, **kw):
    st = os.stat(path, **kw)
    return (st.st_atime_ns, st.st_mtime_ns)


print("-- utime")
t(lambda: os.utime(p, (1, 2)))
t(lambda: times(p))
t(lambda: os.utime(p, (1.5, 2.25)))
t(lambda: times(p))
t(lambda: os.utime(p, (-1.5, 2.999999999999)))
t(lambda: times(p))
t(lambda: os.utime(p, ns=(10 ** 9 + 5, 3 * 10 ** 9 + 7)))
t(lambda: times(p))
t(lambda: os.utime(p, (1, 2), ns=(1, 2)))
t(lambda: os.utime(p, [1, 2]))
t(lambda: os.utime(p, (1,)))
t(lambda: os.utime(p, ("a", 2)))
t(lambda: os.utime(p, (float("nan"), 2)))
t(lambda: os.utime(p, (1e300, 2)))
t(lambda: os.utime(p, ns=(1.5, 2)))
t(lambda: os.utime(p, ns=[1, 2]))
t(lambda: os.utime(p, ns=("a", 2)))
t(lambda: os.utime(p, ns=(2 ** 100, 2)))
t(lambda: os.utime("ln", (5, 6), dir_fd=dfd, follow_symlinks=False))
t(lambda: (times(d + "/ln", follow_symlinks=False), times(p)))
t(lambda: os.utime("f", (9, 10), dir_fd=dfd))
t(lambda: times(p))
t(lambda: os.utime(fd, (11, 12)))
t(lambda: times(p))
t(lambda: os.utime(fd, ns=(13, 14)))
t(lambda: times(p))
t(lambda: os.utime(fd, (1, 2), follow_symlinks=False))
t(lambda: os.utime(fd, (1, 2), dir_fd=dfd))
t(lambda: os.utime(99, (1, 2)))
t(lambda: os.utime(d + "/nope", (1, 2)))
t(lambda: os.utime(p))
t(lambda: abs(os.stat(p).st_mtime - __import__("time").time()) < 60)
t(lambda: os.utime(p, times=None, ns=None))

print("-- fwalk, rmtree")
t(lambda: shutil.rmtree.avoids_symlink_attacks)
for sub in ("a", "a/b", "a/b/c", "x"):
    os.mkdir(os.path.join(d, sub))
for n in ("a/1", "a/b/2", "a/b/c/3", "x/4"):
    with open(os.path.join(d, n), "w") as fh:
        fh.write(n)
os.symlink(d + "/x", d + "/a/linkdir")
walked = []
for root, dirs, files, rootfd in os.fwalk(d + "/a"):
    walked.append((os.path.relpath(root, d), sorted(dirs), sorted(files), isinstance(rootfd, int)))
print(sorted(walked))
up = [os.path.relpath(root, d) for root, dirs, files, rootfd in os.fwalk(d + "/a", topdown=False, follow_symlinks=True)]
print(sorted(up), up[-1], up.index("a/b/c") < up.index("a/b"))
shutil.rmtree(d + "/a")
t(lambda: (os.path.exists(d + "/a"), os.path.exists(d + "/x/4")))
errs = []
shutil.rmtree(d + "/missing", onerror=lambda f, path, e: errs.append((f.__name__, os.path.basename(path), e[0].__name__)))
print(errs)
os.symlink(d + "/x", d + "/xl")
t(lambda: shutil.rmtree(d + "/xl"))
with tempfile.TemporaryDirectory() as td:
    os.makedirs(td + "/q/r")
    open(td + "/q/r/f", "w").close()
t(lambda: os.path.exists(td))

os.close(fd)
os.close(dfd)
shutil.rmtree(d)
t(lambda: os.path.exists(d))


def arg(ev, i, x):
    if ev == "open" and i == 2:
        # The flags differ by system: the access mode and close-on-exec say what open did.
        return (x & os.O_ACCMODE, bool(x & os.O_CLOEXEC))
    if ev == "os.chown" and i in (1, 2) and x in (uid, gid):
        return "uid" if i == 1 else "gid"
    return x if isinstance(x, int) or x is None else type(x).__name__


for row in sorted({(ev, tuple(arg(ev, i, x) for i, x in enumerate(a))) for ev, a in events}, key=repr):
    print(*row)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
