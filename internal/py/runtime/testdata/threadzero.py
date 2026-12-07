import sys, threading

# A call's result, which nothing counts once the callee's frame is gone, stays alive while the
# thread holding it lets others run before it calls with it: here __exit__'s result, whose __bool__
# the with statement calls, while other threads let go of their own objects.
sys.setswitchinterval(1e-6)


class Answer:
    def __init__(self, i):
        self.items = [i, str(i)]

    def __bool__(self):
        return len(self.items) == 3


class Manager:
    def __enter__(self):
        return self

    def __exit__(self, kind, value, tb):
        return Answer(id(value))


caught = [0] * 4


def suppress(k):
    for i in range(200):
        try:
            with Manager():
                raise ValueError(i)
        except ValueError:
            caught[k] += 1


def churn(k):
    for i in range(3000):
        x = [i, (i, k)]


ts = [threading.Thread(target=suppress, args=(k,)) for k in range(4)]
ts += [threading.Thread(target=churn, args=(k,)) for k in range(2)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print(caught)
