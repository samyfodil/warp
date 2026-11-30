import os, threading, time, signal

r, w = os.pipe()
out = []
t = threading.Thread(target=lambda: out.append(os.read(r, 5)))
t.start()
time.sleep(0.1)
print("main runs while a reader waits", out)
os.write(w, b"hello")
t.join()
print(out)

got = []
signal.signal(signal.SIGALRM, lambda s, f: got.append(s))
signal.setitimer(signal.ITIMER_REAL, 0.1)
threading.Timer(0.4, lambda: os.write(w, b"x")).start()
print(os.read(r, 1), got == [signal.SIGALRM])

def boom(s, f):
    raise RuntimeError("boom")
signal.signal(signal.SIGALRM, boom)
signal.setitimer(signal.ITIMER_REAL, 0.1)
try:
    os.read(r, 1)
except RuntimeError as e:
    print(e)
signal.signal(signal.SIGALRM, signal.SIG_DFL)

with open(r, "rb", buffering=0, closefd=False) as f:
    signal.signal(signal.SIGALRM, lambda s, f: got.append(s))
    signal.setitimer(signal.ITIMER_REAL, 0.1)
    threading.Timer(0.3, lambda: os.write(w, b"z")).start()
    print(f.read(1), len(got))
    os.set_blocking(r, False)
    print(f.read(1), f.readall(), f.readinto(bytearray(2)))
    try:
        os.read(r, 1)
    except BlockingIOError as e:
        print("EAGAIN", type(e).__name__)
    os.write(w, b"ab")
    print(f.readall())

os.set_blocking(w, False)
n = 0
try:
    while True:
        n += os.write(w, b"x" * 65536)
except BlockingIOError:
    print("full", n > 0)
with open(w, "wb", buffering=0, closefd=False) as wf:
    print(wf.write(b"y"))
os.close(r)
os.close(w)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
