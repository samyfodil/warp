# A signal interrupts a write blocked on a full pipe: its handler runs and its exception propagates, for
# os.write and buffered writes, with a reader thread making the write partial (test_io's
# test_interrupted_write_buffered). The data is made before the alarm is set, as there. A loaded
# machine can take a second anywhere: without the reader the alarm is set inside the try, as it can
# fire before alarm() returns, and with it the reader sets the alarm once it has the write's first
# byte, as an alarm before the write would leave the reader waiting for good.
import os, signal, io, threading, time, _thread
def handler(s, f):
    1 / 0
signal.signal(signal.SIGALRM, handler)
data = b"x" * (1 << 22)
r, w = os.pipe()
try:
    signal.alarm(1)
    os.write(w, data)
except ZeroDivisionError:
    print("raw write interrupted")
signal.alarm(0)
os.close(r); os.close(w)
r, w = os.pipe()
wio = io.open(w, "wb", closefd=False)
try:
    signal.alarm(1)
    wio.write(data)
except ZeroDivisionError:
    print("buffered write interrupted")
signal.alarm(0)
r2, w2 = os.pipe()
def _read():
    os.read(r2, 1)
    signal.alarm(1)
t = threading.Thread(target=_read, daemon=True)
signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGALRM])
t.start()
signal.pthread_sigmask(signal.SIG_UNBLOCK, [signal.SIGALRM])
wio2 = io.open(w2, "wb", closefd=False)
try:
    wio2.write(data)
except ZeroDivisionError:
    print("buffered write with reader interrupted")
signal.alarm(0)
t.join()

# The handler also runs between the raw writes of one buffered write or flush when the pipe never
# stays full: the reader signals at the first byte and drains the rest.
def drained(buffering):
    r, w = os.pipe()
    total = 0
    def drain():
        nonlocal total
        total += len(os.read(r, 1))
        os.kill(os.getpid(), signal.SIGALRM)
        while chunk := os.read(r, 1 << 16):
            total += len(chunk)
    signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGALRM])
    t = threading.Thread(target=drain)
    t.start()
    signal.pthread_sigmask(signal.SIG_UNBLOCK, [signal.SIGALRM])
    wio = io.open(w, "wb", buffering)
    try:
        wio.write(data[:1 << 20])
        wio.flush()
    except ZeroDivisionError:
        print("interrupted while drained", total < 1 << 19)
    wio.close()
    t.join()
    os.close(r)
drained(-1)
drained(1 << 21)

# A signal the main thread has yet to handle does not cut another thread's write short.
got = []
signal.signal(signal.SIGINT, lambda s, f: got.append(s))
r, w = os.pipe()
counts = []
def write():
    time.sleep(0.05)
    _thread.interrupt_main()
    counts.append(os.write(w, data[:1 << 20]))
    os.close(w)
def drain():
    while os.read(r, 1 << 16):
        pass
threads = [threading.Thread(target=drain), threading.Thread(target=write)]
for t in threads:
    t.start()
for t in reversed(threads):
    t.join()
print("write in a thread", counts == [1 << 20], got == [signal.SIGINT])
os.close(r)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
