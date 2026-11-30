import os, socket, tempfile, threading

data = bytes(range(256)) * 400
f = tempfile.TemporaryFile()
f.write(data)
f.flush()
a, b = socket.socketpair()
got = []
def drain(n):
    buf = b""
    while len(buf) < n:
        buf += b.recv(65536)
    got.append(buf)
t = threading.Thread(target=drain, args=(1000,))
t.start()
print(os.sendfile(a.fileno(), f.fileno(), 10, 1000))
t.join()
print(got[-1] == data[10:1010])
t = threading.Thread(target=drain, args=(len(data),))
t.start()
f.seek(0)
print(a.sendfile(f), f.tell() == len(data))
t.join()
print(got[-1] == data)
print(os.sendfile(a.fileno(), f.fileno(), len(data), 10))
for args in [(a.fileno(), f.fileno(), "x", 1), (a.fileno(), 2**40, 0, 1), (a.fileno(), f.fileno(), 0, "1")]:
    try:
        os.sendfile(*args)
    except Exception as e:
        print(type(e).__name__, e)
r, w = os.pipe()
os.close(r); os.close(w)
try:
    os.sendfile(a.fileno(), r, 0, 1)
except OSError as e:
    print(type(e).__name__, e.errno)
a.setblocking(False)
n = 0
try:
    while True:
        n += os.sendfile(a.fileno(), f.fileno(), 0, len(data))
except BlockingIOError:
    print("full", n > 0)
a.close(); b.close(); f.close()


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
