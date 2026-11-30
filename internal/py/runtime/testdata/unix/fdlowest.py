import errno, fcntl, os

fds = [os.open(os.devnull, os.O_RDONLY) for _ in range(6)]
base = fds[0]
print([f - base for f in fds])
os.close(fds[1])
os.close(fds[4])
a = os.open(os.devnull, os.O_RDONLY)
b = os.dup(fds[0])
c = os.open(os.devnull, os.O_RDONLY)
print(a - base, b - base, c > fds[5])
os.close(fds[2])
d = fcntl.fcntl(fds[0], fcntl.F_DUPFD, base + 3)
e = fcntl.fcntl(fds[0], fcntl.F_DUPFD, base)
print(d > fds[5], d != c, e - base)
os.close(a)
os.close(fds[0])
print(os.open(os.devnull, os.O_RDONLY) - base, os.dup(e) - base)
r, w = os.pipe()
print(r > fds[5] and w > r)
for fd, fd2 in [(e, -1), (e, -2**31)]:
    try:
        os.dup2(fd, fd2)
    except OSError as x:
        print("dup2", fd2, errno.errorcode[x.errno])
os.close(e)
print(os.open(os.devnull, os.O_RDONLY) - base)
