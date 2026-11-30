import os
import select as S
import selectors


def err(f, *a, **k):
    try:
        return f(*a, **k)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)


kq = S.kqueue()
r, w = os.pipe()
print(type(kq).__name__, kq.closed, kq.fileno() > 2, err(S.kqueue, 1), err(S.kqueue, x=1), err(type, "x", (S.kqueue,), {}))
ev = S.kevent(r)
print(ev.ident == r, ev.filter, ev.flags, ev.fflags, ev.data, ev.udata, ev.filter == S.KQ_FILTER_READ, ev.flags == S.KQ_EV_ADD)
print(kq.control([ev], 0), kq.control(None, 4, 0))
os.write(w, b"abc")
got = kq.control(None, 4, 1)
print(len(got), got[0].ident == r, got[0].filter, got[0].data, type(got[0]).__name__)
kq.control([S.kevent(r, S.KQ_FILTER_READ, S.KQ_EV_DELETE)], 0)
print(kq.control(None, 4, 0))
wev = S.kevent(w, S.KQ_FILTER_WRITE, S.KQ_EV_ADD | S.KQ_EV_ONESHOT, udata=12345)
got = kq.control([wev], 2, 0.5)
print(len(got), got[0].ident == w, got[0].filter, got[0].udata, got[0].data > 0)
print(err(kq.control, None, -1), err(kq.control, [1], 0), err(kq.control, None, 1, "x"), err(kq.control, None, 1, -1), err(kq.control, 5, 1))
e1, e2 = S.kevent(1), S.kevent(2)
print(e1 < e2, e1 == S.kevent(1), e1 != e2, err(hash, e1), (e1 == 1), S.kevent(1, udata=2**64 - 1).udata, S.kevent(1, data=-1).data)
print(err(S.kevent), err(S.kevent, 1, 2**20), err(S.kevent, 1, x=1), err(S.kevent, -1), err(S.kevent, "x"), err(S.kevent, 1, udata="x"))
e = S.kevent(3)
e.flags = 2**17
e.data = -5
print(e.flags, e.data, err(delattr, e, "flags"))
print(S.kevent(3, 0, 0).filter, S.kevent(1, flags=2**16 + 1).flags)
kq.close(); kq.close()
print(kq.closed, err(kq.fileno), err(kq.control, None, 0))
print(selectors.DefaultSelector.__name__)
sel = selectors.DefaultSelector()
sel.register(r, selectors.EVENT_READ, "d")
print([(k.fd == r, k.data, m) for k, m in sel.select(0)])
sel.close()


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
