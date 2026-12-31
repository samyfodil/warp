# A buffered object is locked while it works on its raw stream (bufferedio.c's ENTER_BUFFERED): a
# call from the same thread raises RuntimeError, from a signal handler or the raw stream itself,
# and another thread waits.
import io, os, signal, threading, time


def attempt(label, f):
    try:
        r = f()
        print(label, "ok", r if isinstance(r, (bytes, type(None))) else type(r).__name__)
    except RuntimeError as e:
        print(label, e)


# A SIGALRM handler writes to the file a large write is on its way into.
r, w = os.pipe()
got = bytearray()
def drain():
    got.extend(os.read(r, 1))
    os.kill(os.getpid(), signal.SIGALRM)
    while chunk := os.read(r, 1 << 16):
        got.extend(chunk)
def handler(s, f):
    attempt("write", lambda: wio.write(b"handler"))
    attempt("flush", wio.flush)
    attempt("truncate", wio.truncate)
    attempt("detach", wio.detach)
    attempt("close", wio.close)
signal.signal(signal.SIGALRM, handler)
signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGALRM])
t = threading.Thread(target=drain, daemon=True)
t.start()
signal.pthread_sigmask(signal.SIG_UNBLOCK, [signal.SIGALRM])
wio = io.open(w, "wb")
wio.raw.name = "pipe"
data = bytes(range(256)) * (1 << 12)
print(wio.write(data))
wio.close()
t.join()
os.close(r)
print("received", len(got), got == data)


class Raw(io.RawIOBase):
    name = "raw"

    def __init__(self, data=b""):
        self.data = bytearray(data)
        self.out = bytearray()
        self.hook = None

    def readable(self):
        return True

    def writable(self):
        return True

    def seekable(self):
        return True

    def run(self):
        hook, self.hook = self.hook, None
        if hook:
            hook()

    def readinto(self, b):
        self.run()
        n = min(len(b), len(self.data))
        b[:n] = self.data[:n]
        del self.data[:n]
        return n

    def write(self, b):
        self.run()
        self.out += b
        return len(b)

    def seek(self, pos, whence=0):
        return 0

    def tell(self):
        return 0

    def truncate(self, pos=None):
        self.run()
        return 0


def writes(f):
    attempt("write", lambda: f.write(b"inner"))
    attempt("write nothing", lambda: f.write(b""))
    attempt("flush", f.flush)
    attempt("truncate", f.truncate)
    attempt("seek", lambda: f.seek(0))
    attempt("tell", f.tell)
    attempt("detach", f.detach)
    attempt("close", f.close)


def reads(f):
    attempt("read", f.read)
    attempt("read 5", lambda: f.read(5))
    attempt("read 0", lambda: f.read(0))
    attempt("read1", lambda: f.read1(5))
    attempt("read1 0", lambda: f.read1(0))
    attempt("readinto", lambda: f.readinto(bytearray(5)))
    attempt("readinto 0", lambda: f.readinto(bytearray()))
    attempt("readinto1", lambda: f.readinto1(bytearray(5)))
    attempt("readline", f.readline)
    attempt("readline 0", lambda: f.readline(0))
    attempt("next", lambda: next(f))
    attempt("peek", f.peek)
    attempt("seek", lambda: f.seek(0))
    attempt("tell", f.tell)
    attempt("close", f.close)


for cls in (io.BufferedWriter, io.BufferedRandom):
    print(cls.__name__)
    raw = Raw()
    f = cls(raw, 8)
    raw.hook = lambda: writes(f)
    print(f.write(b"outer" * 4))
    raw.hook = lambda: writes(f)
    f.write(b"tail")
    f.flush()
    raw.hook = lambda: writes(f)
    f.truncate(0)
    # An exception from the reentrant call leaves the buffer to the next flush, unlocked.
    f.write(b"kept")
    raw.hook = lambda: f.write(b"inner")
    attempt("escaping", f.flush)
    f.flush()
    print(bytes(raw.out))
    f.close()
    print(f.closed)

print("reading")
for cls in (io.BufferedReader, io.BufferedRandom):
    print(cls.__name__)
    raw = Raw(b"line one\nline two\n")
    f = cls(raw, 8)
    raw.hook = lambda: reads(f)
    print(f.read(3))
    raw.hook = lambda: reads(f)
    print(f.readline())
    raw.hook = lambda: reads(f)
    print(f.read())

print("pair")
rraw, wraw = Raw(b"abc"), Raw()
pair = io.BufferedRWPair(rraw, wraw, 8)
def paired():
    attempt("write", lambda: pair.write(b"inner"))
    attempt("flush", pair.flush)
    attempt("read", lambda: pair.read(3))
wraw.hook = paired
pair.write(b"outer" * 4)
print(bytes(wraw.out))


# Threads take turns: each write's bytes stay together, and each byte is read once.
class Slow(Raw):
    def write(self, b):
        time.sleep(0.001)
        n = min(len(b), 7)
        self.out += b[:n]
        return n

    def readinto(self, b):
        time.sleep(0.001)
        return super().readinto(memoryview(b)[:7])


raw = Slow()
f = io.BufferedWriter(raw, 16)
def write(c):
    for i in range(10):
        f.write(c * 23)
threads = [threading.Thread(target=write, args=(c,)) for c in (b"a", b"b", b"c")]
for t in threads:
    t.start()
for t in threads:
    t.join()
f.flush()
runs, start = [], 0
for i in range(1, len(raw.out) + 1):
    if i == len(raw.out) or raw.out[i] != raw.out[start]:
        runs.append(i - start)
        start = i
print(len(raw.out), all(n % 23 == 0 for n in runs))

# Short reads are answered from the buffer without the lock while another thread is in a long one.
data = bytes(range(256)) * 4
f = io.BufferedReader(Slow(data), 16)
got = []
def read(peek):
    while True:
        for n in (1, 19):
            if peek:
                f.peek()
            if not (chunk := f.read(n)):
                return
            got.append(chunk)
threads = [threading.Thread(target=read, args=(i == 0,)) for i in range(5)]
for t in threads:
    t.start()
for t in threads:
    t.join()
print(sorted(b"".join(got)) == sorted(data))


# A wait for another thread's lock runs no signal handler: it runs once the call has the lock.
held, done = threading.Event(), []
class Held(Raw):
    def write(self, b):
        if not held.is_set():
            held.set()
            time.sleep(0.5)
            done.append(True)
        return super().write(b)


f = io.BufferedWriter(Held(), 8)
signal.signal(signal.SIGALRM, lambda s, frame: print("alarm after the holder", bool(done)))
t = threading.Thread(target=f.write, args=(b"x" * 32,))
t.start()
held.wait()
signal.setitimer(signal.ITIMER_REAL, 0.1)
f.write(b"y")
time.sleep(0.01)
t.join()
