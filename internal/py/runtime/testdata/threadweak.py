import sys, threading, weakref

# A weak reference's referent, which the reference does not count, stays alive while comparing or
# hashing calls into it: the call lets other threads run before it counts its arguments, and one of
# them lets go of the referent's last holder there.
sys.setswitchinterval(1e-6)


class K:
    def __init__(self, i):
        self.items = [i, str(i)]

    def __eq__(self, other):
        return isinstance(other, K) and self.items[0] == other.items[0]

    def __hash__(self):
        return self.items[0]


slots = [K(i) for i in range(8)]
done = False
seen = [0, 0]


def compare(k):
    for i in range(1000):
        a, b = weakref.ref(slots[i % 8]), weakref.ref(slots[(i + 3) % 8])
        p = weakref.proxy(slots[(i + 5) % 8])
        try:
            if a == b or p == slots[0]:
                seen[k] += 1
            hash(a)
        except (ReferenceError, TypeError):
            pass


def churn(k):
    i = 0
    while not done:
        slots[i % 8] = K(i % 8)
        i += 1


cs = [threading.Thread(target=compare, args=(k,)) for k in range(2)]
ws = [threading.Thread(target=churn, args=(k,)) for k in range(2)]
for t in cs + ws:
    t.start()
for t in cs:
    t.join()
done = True
for t in ws:
    t.join()
print("done")
