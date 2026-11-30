import os, tempfile
d = tempfile.mkdtemp(dir=os.path.expanduser("~"))
p = os.path.join(d, "f")
open(p, "w").close()
os.setxattr(p, "user.color", b"blue")
os.setxattr(p, b"user.size", bytearray(b"x" * 300))
print(os.getxattr(p, "user.color"), len(os.getxattr(p, "user.size")), sorted(os.listxattr(p)))
fd = os.open(p, os.O_RDONLY)
print(os.getxattr(fd, "user.color"), sorted(os.listxattr(fd)))
os.removexattr(p, "user.color")
print(sorted(os.listxattr(p)), os.XATTR_CREATE, os.XATTR_REPLACE, os.XATTR_SIZE_MAX)
os.symlink(p, os.path.join(d, "l"))
for f in (lambda: os.getxattr(p, "user.nope"), lambda: os.setxattr(p, "user.size", b"y", os.XATTR_CREATE), lambda: os.getxattr(os.path.join(d, "no"), "user.x"),
          lambda: os.getxattr(fd, "user.x", follow_symlinks=False), lambda: os.removexattr(p, "user.nope"), lambda: os.getxattr(p), lambda: os.setxattr(p, "user.a", "str"),
          lambda: os.listxattr(os.path.join(d, "l"), follow_symlinks=False), lambda: sorted(os.listxattr(None)) is not None):
    try:
        print(f())
    except Exception as e:
        print(type(e).__name__, str(e).replace(d, "D"))
os.close(fd)
import shutil
shutil.rmtree(d)

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
