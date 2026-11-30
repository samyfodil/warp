# A signal interrupts a write blocked on a full pipe: its handler runs and its exception propagates, for
# os.write and buffered writes, with a reader thread making the write partial (test_io's
# test_interrupted_write_buffered).
import os, signal, io, threading
def handler(s, f):
    1 / 0
signal.signal(signal.SIGALRM, handler)
r, w = os.pipe()
signal.alarm(1)
try:
    os.write(w, b"x" * (1 << 22))
except ZeroDivisionError:
    print("raw write interrupted")
signal.alarm(0)
os.close(r); os.close(w)
r, w = os.pipe()
wio = io.open(w, "wb", closefd=False)
signal.alarm(1)
try:
    wio.write(b"x" * (1 << 22))
except ZeroDivisionError:
    print("buffered write interrupted")
signal.alarm(0)
r2, w2 = os.pipe()
def _read():
    os.read(r2, 1)
t = threading.Thread(target=_read, daemon=True)
signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGALRM])
t.start()
signal.pthread_sigmask(signal.SIG_UNBLOCK, [signal.SIGALRM])
wio2 = io.open(w2, "wb", closefd=False)
signal.alarm(1)
try:
    wio2.write(b"x" * (1 << 22))
except ZeroDivisionError:
    print("buffered write with reader interrupted")
signal.alarm(0)
t.join()


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
