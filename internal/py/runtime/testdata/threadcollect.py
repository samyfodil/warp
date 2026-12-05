import gc, sys, threading

# A collection another thread runs while this one waits to finish a call keeps the call's result:
# the frame's live registers are counted at the call, at module level and in a function.
sys.setswitchinterval(1e-6)
done = False

def collector():
    while not done:
        gc.collect()

t = threading.Thread(target=collector, daemon=True)
t.start()
n = 0
for i in range(1000):
    n += len([i, (i,), {"k": i}])

def f():
    m = 0
    for i in range(1000):
        m += len([i, (i,), {"k": i}])
    return m

m = f()
done = True
t.join()
print(n, m)
