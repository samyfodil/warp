import threading, _thread, queue, time, sys

# switch often, so few iterations contend
sys.setswitchinterval(0.0002)

# start and join
results = [None] * 4
def square(i):
    results[i] = i * i
ts = [threading.Thread(target=square, args=(i,)) for i in range(4)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print("join", results, [t.is_alive() for t in ts])

# a lock keeps a shared counter exact across switches
count = [0]
lock = threading.Lock()
def bump(n):
    for _ in range(n):
        with lock:
            v = count[0]
            count[0] = v + 1
ts = [threading.Thread(target=bump, args=(3000,)) for _ in range(4)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print("counter", count[0], lock.locked())

# a busy loop waiting for another thread needs the holder to be switched out
flag = [False]
seen = []
def spinner():
    n = 0
    while not flag[0]:
        n += 1
    seen.append("spinner saw flag")
s = threading.Thread(target=spinner)
s.start()
def setter():
    flag[0] = True
threading.Thread(target=setter).start()
s.join()
print(seen)

# the main thread spins too, while a worker computes
done = [0]
def work():
    total = 0
    for i in range(20000):
        total += i
    done[0] = total
w = threading.Thread(target=work)
w.start()
while done[0] == 0:
    pass
w.join()
print("work", done[0])

# native loops in several threads at once, switched at their back edges
def mix(n):
    t = 0
    for i in range(n):
        t += i * 23 % 13
    return t
print("mix", mix(52))
sums = [0, 0, 0]
def mixer(k):
    sums[k] = mix(30000 + k)
ts = [threading.Thread(target=mixer, args=(k,)) for k in range(3)]
for t in ts:
    t.start()
mine = mix(30003)
for t in ts:
    t.join()
print("native threads", sums, mine)

# Condition: a consumer waits for items
cond = threading.Condition()
items = []
got = []
def consumer():
    with cond:
        while len(got) < 3:
            while not items:
                cond.wait()
            got.append(items.pop(0))
c = threading.Thread(target=consumer)
c.start()
for i in range(3):
    with cond:
        items.append(i)
        cond.notify()
    time.sleep(0.001)
c.join()
print("cond", got)

# Event
ev = threading.Event()
order = []
def waiter(k):
    ev.wait()
    with lock:
        order.append(k)
ws = [threading.Thread(target=waiter, args=(k,)) for k in range(3)]
for t in ws:
    t.start()
time.sleep(0.01)
print("event before", order, ev.is_set())
ev.set()
for t in ws:
    t.join()
print("event after", sorted(order), ev.wait(0))
ev.clear()
print("event timeout", ev.wait(0.01))

# Semaphore bounds the threads inside
sem = threading.BoundedSemaphore(2)
inside = [0]
peak = [0]
gate = threading.Event()
def guarded():
    with sem:
        with lock:
            inside[0] += 1
            peak[0] = max(peak[0], inside[0])
        gate.wait()
        with lock:
            inside[0] -= 1
ts = [threading.Thread(target=guarded) for _ in range(6)]
for t in ts:
    t.start()
while inside[0] < 2:
    time.sleep(0.001)
time.sleep(0.01)
print("semaphore inside", inside[0])
gate.set()
for t in ts:
    t.join()
print("semaphore peak", peak[0])
try:
    sem.release()
except ValueError as e:
    print("bounded", e)

# Barrier
bar = threading.Barrier(3)
ids = []
def at_barrier():
    i = bar.wait()
    with lock:
        ids.append(i)
ts = [threading.Thread(target=at_barrier) for _ in range(3)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print("barrier", sorted(ids), bar.broken)

# queue: producer and consumer block on each other
q = queue.Queue(maxsize=2)
out = []
def producer():
    for i in range(10):
        q.put(i)
    q.put(None)
def drain():
    while True:
        x = q.get()
        q.task_done()
        if x is None:
            break
        out.append(x)
p = threading.Thread(target=producer)
d = threading.Thread(target=drain)
d.start()
p.start()
p.join()
d.join()
q.join()
print("queue", out, q.empty())
try:
    q.get(timeout=0.01)
except queue.Empty:
    print("queue empty after timeout")
lq = queue.LifoQueue()
for i in range(3):
    lq.put(i)
pq = queue.PriorityQueue()
for i in (5, 1, 3):
    pq.put(i)
print("lifo", [lq.get() for _ in range(3)], "priority", [pq.get() for _ in range(3)])

# thread-local data
loc = threading.local()
loc.x = "main"
vals = []
def local_worker(k):
    loc.x = k
    time.sleep(0.001)
    with lock:
        vals.append(loc.x == k)
ts = [threading.Thread(target=local_worker, args=(k,)) for k in range(3)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print("local", vals, loc.x)

# lock timeouts against a holder in another thread
held = threading.Lock()
release_it = threading.Event()
def holder():
    with held:
        release_it.wait()
h = threading.Thread(target=holder)
h.start()
while not held.locked():
    time.sleep(0.001)
print("timeout acquire", held.acquire(timeout=0.01), held.acquire(blocking=False))
release_it.set()
h.join()
print("after release", held.acquire(timeout=1), held.locked())
held.release()

# RLock
rl = threading.RLock()
with rl:
    with rl:
        print("rlock", rl._is_owned(), rl._recursion_count())
print("rlock released", rl._is_owned())
def foreign_release():
    try:
        rl.release()
    except RuntimeError as e:
        print("foreign", e)
rl.acquire()
t = threading.Thread(target=foreign_release)
t.start()
t.join()
rl.release()

# exceptions in a thread go to threading.excepthook
caught = []
def hook(args):
    caught.append((args.exc_type.__name__, str(args.exc_value), args.thread.name))
threading.excepthook = hook
def boom():
    raise ValueError("bad")
t = threading.Thread(target=boom, name="boomer")
t.start()
t.join()
print("excepthook", caught)
threading.excepthook = threading.__excepthook__

# names, idents and counts
names = []
def named():
    names.append((threading.current_thread().name, threading.get_ident() != threading.main_thread().ident))
t = threading.Thread(target=named, name="worker-x")
t.start()
t.join()
print("names", names, threading.current_thread().name, threading.active_count())
print("repr", repr(t).startswith("<Thread(worker-x, stopped"), t.ident is not None)

# _thread directly
sig = _thread.allocate_lock()
sig.acquire()
box = []
def raw(a, b=0):
    box.append(a + b)
    sig.release()
_thread.start_new_thread(raw, (1,), {"b": 2})
sig.acquire()
print("raw", box, type(sig).__name__, repr(_thread.allocate_lock()).startswith("<unlocked _thread.lock object"))
try:
    _thread.start_new_thread(raw, [1])
except TypeError as e:
    print("raw error", e)
def quits():
    _thread.exit()
_thread.start_new_thread(quits, ())

# a sleeping thread lets the others run
stop = [False]
ticks = [0]
def ticker():
    while not stop[0]:
        ticks[0] += 1
tk = threading.Thread(target=ticker)
tk.start()
while ticks[0] == 0:
    pass
before = ticks[0]
time.sleep(0.02)
after = ticks[0]
stop[0] = True
tk.join()
print("ran during sleep", after > before)

print("switch interval", sys.getswitchinterval())
sys.setswitchinterval(0.005)
print("switch interval", sys.getswitchinterval())

# a daemon thread blocked forever does not keep the program alive
forever = threading.Event()
threading.Thread(target=forever.wait, daemon=True).start()

# a non-daemon thread still running at the end is joined
late = []
# It starts on main's last line, which a slow machine could otherwise print after it.
main_done = threading.Event()
def finisher():
    main_done.wait()
    time.sleep(0.02)
    late.append(1)
    print("finisher done")
threading.Thread(target=finisher).start()
print("main done")
main_done.set()
