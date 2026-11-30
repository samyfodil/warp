import sys, threading

# Threads switch at nearly every safe point while exceptions unwind through a finally to the
# caller's handler; the other threads let go of objects all the while. Each exception reaches its
# handler alive, with its traceback.
sys.setswitchinterval(1e-6)

class Box:
    def __init__(self, k):
        self.k = k

def inner(k):
    b = Box(k)
    raise ValueError(k, b)

def middle(k):
    held = [k]
    try:
        inner(k)
    finally:
        del held

out = []
def worker(w):
    got = []
    for k in range(300):
        try:
            middle(k)
        except ValueError as e:
            tb = e.__traceback__
            names = []
            while tb is not None:
                names.append(tb.tb_frame.f_code.co_name)
                tb = tb.tb_next
            got.append((e.args[0], e.args[1].k, tuple(names)))
    out.append((w, len(got), all(a == b and n == ("worker", "middle", "inner") for a, b, n in got)))

ts = [threading.Thread(target=worker, args=(w,)) for w in range(4)]
for t in ts:
    t.start()
n = 0
while any(t.is_alive() for t in ts):
    for i in range(20):
        n += len([i, (i,), {"k": i}])
for t in ts:
    t.join()
print(sorted(out))
