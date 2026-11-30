# os.eventfd, eventfd_read, eventfd_write, memfd_create and pidfd_open: counters, semaphores,
# non-blocking reads, the flags as inheritable and blocking state, and the argument converters.
import os
import sys

def t(f):
    try: print(repr(f()))
    except Exception as e: print(type(e).__name__, e)
fd = os.eventfd(0)
print(os.get_inheritable(fd), os.get_blocking(fd))
t(lambda: os.eventfd_write(fd, 3)); t(lambda: os.eventfd_write(fd, 4)); t(lambda: os.eventfd_read(fd))
t(lambda: os.eventfd_write(fd, 2**64 - 2)); t(lambda: os.eventfd_read(fd))
t(lambda: os.eventfd_write(fd, 2**64)); t(lambda: os.eventfd_write(fd, -1)); t(lambda: os.eventfd_write(fd, "1"))
t(lambda: os.eventfd_write(fd, 1.5))
os.close(fd)
nb = os.eventfd(0, os.EFD_NONBLOCK | os.EFD_CLOEXEC)
print(os.get_blocking(nb)); t(lambda: os.eventfd_read(nb))
sem = os.eventfd(3, flags=os.EFD_SEMAPHORE)
print(os.get_inheritable(sem)); t(lambda: [os.eventfd_read(sem) for _ in range(3)])
t(lambda: os.read(sem, 8) if False else os.write(sem, (5).to_bytes(8, sys.byteorder))); t(lambda: os.eventfd_read(sem))
t(lambda: os.eventfd(-1)); t(lambda: os.eventfd(2**32)); t(lambda: os.eventfd("1")); t(lambda: os.eventfd(1.5))
t(lambda: os.eventfd(0, 1 << 20)); t(lambda: os.eventfd_read(99)); t(lambda: os.eventfd_write(99, 1))
t(lambda: os.eventfd(initval=0, flags=0) >= 0)
m = os.memfd_create("warp")
print(os.get_inheritable(m))
os.write(m, b"hello"); os.lseek(m, 0, 0); print(os.read(m, 10))
m2 = os.memfd_create(b"b", os.MFD_ALLOW_SEALING); print(os.get_inheritable(m2))
t(lambda: os.memfd_create("a\0b")); t(lambda: os.memfd_create(1)); t(lambda: os.memfd_create("x", 1 << 20))
t(lambda: os.memfd_create(name="n", flags=0) >= 0)
p = os.pidfd_open(os.getpid()); print(os.get_inheritable(p))
t(lambda: os.pidfd_open(-5)); t(lambda: os.pidfd_open(os.getpid(), 1 << 20)); t(lambda: os.pidfd_open(2**40))
t(lambda: os.pidfd_open("1")); t(lambda: os.pidfd_open(pid=os.getpid(), flags=0) >= 0)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
