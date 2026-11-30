import os
import select as S
import selectors


def err(f, *a, **k):
    try:
        return f(*a, **k)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)


ep = S.epoll()
r2, w2 = os.pipe()
ep.register(r2, S.EPOLLIN); ep.register(w2)
print(sorted(ep.poll(0)), ep.closed, type(ep).__name__, ep.fileno() > 2, err(ep.register, r2), err(ep.modify, 999, 1), err(ep.poll, maxevents=0))
os.write(w2, b"y"); ep.modify(w2, 0)
print(ep.poll(1), ep.poll(timeout=0.01, maxevents=5)); ep.unregister(r2); print(ep.poll(0))
with S.epoll() as e2:
    print(e2.closed)
print(e2.closed, err(e2.fileno), err(e2.poll), err(type, "x", (S.epoll,), {}), err(S.epoll, 0), err(S.epoll, flags=5))
ep.close(); ep.close(); print(ep.closed)
sel = selectors.DefaultSelector(); sel.register(r2, selectors.EVENT_READ, "data"); print([(k.fd == r2, k.data, ev) for k, ev in sel.select(0)]); sel.close()
print(selectors.DefaultSelector.__name__)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
