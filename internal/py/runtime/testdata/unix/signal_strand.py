# A handler that raises leaves the other pending signals for the next safe point, even after its own
# safe points withdrew the GIL drop request.
import signal, os
seen = []
def h_int(s, f):
    for i in range(2000): pass
    raise KeyboardInterrupt
signal.signal(signal.SIGINT, h_int)
signal.signal(signal.SIGUSR1, lambda s, f: seen.append("usr1"))
both = {signal.SIGINT, signal.SIGUSR1}
signal.pthread_sigmask(signal.SIG_BLOCK, both)
os.kill(os.getpid(), signal.SIGINT)
os.kill(os.getpid(), signal.SIGUSR1)
try:
    signal.pthread_sigmask(signal.SIG_UNBLOCK, both)
    for i in range(2000): pass
except KeyboardInterrupt:
    seen.append("KI")
for i in range(2000): pass
print(seen)
