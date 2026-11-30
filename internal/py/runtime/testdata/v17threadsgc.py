# Hot sites against threads that rebind what the sites cached, and against collections and weakref
# callbacks that run in the middle of attribute reads, subscripts and calls.
import gc
import threading
import weakref
import builtins


class Node:
    count = 0

    def __init__(self, v):
        self.v = v
        self.peer = None

    def __del__(self):
        Node.count += 1
        gc.collect()


def chain(n):
    head = Node(0)
    cur = head
    for i in range(n):
        nxt = Node(i)
        cur.peer = nxt
        nxt.peer = cur
        cur = nxt
    return head


def read_v(o):
    return o.v


def walk(o, n):
    s = 0
    for _ in range(n):
        s += read_v(o)
        o = o.peer
    return s


h = chain(10)
print(walk(h, 300))
del h
gc.collect()
print(Node.count)

# a weakref callback that collects and reads attributes of other objects
alive = []
cb_log = []


class Target:
    def __init__(self, i):
        self.i = i


def callback(ref):
    gc.collect()
    cb_log.append(sum(read_v_i(t) for t in alive))


def read_v_i(o):
    return o.i


for round_ in range(5):
    alive[:] = [Target(i) for i in range(20)]
    refs = [weakref.ref(t, callback) for t in alive[:3]]
    for _ in range(200):
        for t in alive:
            read_v_i(t)
    del refs
    victim = alive.pop(0)
    r = weakref.ref(victim, callback)
    del victim
print(len(cb_log), cb_log[:2])

# a __del__ that mutates a dict the loop is reading
store = {i: i for i in range(50)}


class Mutator:
    def __init__(self, k):
        self.k = k

    def __del__(self):
        store[self.k] = -1
        store.pop(self.k + 1, None)


def sum_store():
    t = 0
    for k in list(store):
        t += store.get(k, 0)
    return t


for i in range(0, 40, 2):
    m = Mutator(i)
    del m
print(sum_store(), len(store))

# threads rebinding builtins and a class attribute while others run the same sites
def f_len(x):
    return len(x)


def f_attr(o):
    return o.v


stop = threading.Event()
outputs = {}


def reader(idx):
    seen = set()
    obj = Node(idx)
    n = 0
    while not stop.is_set() or n < 2000:
        seen.add(type(f_len([1, 2, 3])).__name__)
        seen.add(type(f_attr(obj)).__name__)
        n += 1
    outputs[idx] = sorted(seen)


def flipper():
    real = builtins.len
    for i in range(300):
        builtins.len = lambda x: "str"
        Node.v = property(lambda self: "propv")
        builtins.len = real
        del Node.v
    stop.set()


ts = [threading.Thread(target=reader, args=(i,)) for i in range(3)]
for t in ts:
    t.start()
fl = threading.Thread(target=flipper)
fl.start()
fl.join()
for t in ts:
    t.join()
print(builtins.len([1, 2]), all(set(v) <= {"int", "str"} for v in outputs.values()), len(outputs))

# threads building and dropping reference cycles that finalize with a collect each
fin = []


class Cyc:
    def __init__(self, tag):
        self.tag = tag
        self.me = self

    def __del__(self):
        fin.append(self.tag)


def churn(tag):
    for i in range(200):
        c = Cyc((tag, i))
        c.me = c
        del c
    gc.collect()


ts = [threading.Thread(target=churn, args=(t,)) for t in range(4)]
for t in ts:
    t.start()
for t in ts:
    t.join()
gc.collect()
print(len(fin))

# exceptions with tracebacks holding frames, collected while the sites run
def raiser(n):
    if n:
        return raiser(n - 1)
    raise ValueError("deep")


saved = []
for _ in range(200):
    try:
        raiser(10)
    except ValueError as e:
        saved.append(e)
        if len(saved) > 5:
            saved.pop(0)
gc.collect()
print(len(saved), type(saved[0].__traceback__).__name__)
saved.clear()
gc.collect()
