# What path_t's functions do differently by system: chmod not following a link, unlink of a
# directory, link's default for a symbolic link, fstatvfs of a pipe, and the supports_ sets
# posix._have_functions gives os.py.
import os
import sys
import tempfile


def t(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, getattr(e, "errno", None) or e)


d = os.path.realpath(tempfile.mkdtemp())
p = d + "/f"
with open(p, "w") as fh:
    fh.write("x")
os.symlink("f", d + "/ln")
os.mkdir(d + "/sub")
dfd = os.open(d, os.O_RDONLY)
t(lambda: os.chmod(p, 0o640, follow_symlinks=False))
t(lambda: oct(os.stat(p).st_mode & 0o777))
t(lambda: os.chmod(d + "/ln", 0o600, follow_symlinks=False))
t(lambda: (oct(os.lstat(d + "/ln").st_mode & 0o777), oct(os.stat(p).st_mode & 0o777)))
t(lambda: os.chmod("ln", 0o644, dir_fd=dfd, follow_symlinks=False))
t(lambda: (hasattr(os, "lchmod"), hasattr(os, "chflags")))
if hasattr(os, "lchmod"):
    t(lambda: os.lchmod(d + "/ln", 0o700))
    t(lambda: oct(os.lstat(d + "/ln").st_mode & 0o777))
t(lambda: os.unlink(d + "/sub"))
t(lambda: os.unlink("sub", dir_fd=dfd))
t(lambda: os.link(d + "/ln", d + "/hl_default"))
t(lambda: os.path.islink(d + "/hl_default"))
r, w = os.pipe()
t(lambda: os.fstatvfs(r).f_bsize > 0)
import stat
t(lambda: os.chflags(p, stat.UF_NODUMP))
t(lambda: os.stat(p).st_flags & stat.UF_NODUMP)
t(lambda: os.chflags(p, 0))
t(lambda: os.lchflags(d + "/ln", stat.UF_NODUMP))
t(lambda: (os.lstat(d + "/ln").st_flags & stat.UF_NODUMP, os.stat(p).st_flags & stat.UF_NODUMP))
t(lambda: os.chflags(d + "/ln", 0, follow_symlinks=False))
t(lambda: os.lstat(d + "/ln").st_flags & stat.UF_NODUMP)
t(lambda: os.chflags(d + "/nope", 0))
t(lambda: os.chflags(p, "x"))
t(lambda: os.chflags(p, 2 ** 64))
# execve's descriptor form (HAVE_FEXECVE) comes with os.execve.
for n in ("supports_fd", "supports_dir_fd", "supports_follow_symlinks", "supports_effective_ids"):
    print(n, sorted(f.__name__ for f in getattr(os, n) if f.__name__ != "execve"))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
