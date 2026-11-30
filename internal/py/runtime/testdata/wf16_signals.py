import signal, sys, os

hits = []
def handler(signum, frame):
    hits.append((signal.Signals(signum).name, frame.f_code.co_name))

signal.signal(signal.SIGUSR1, handler)

def deep(n):
    if n == 0:
        os.kill(os.getpid(), signal.SIGUSR1)
        for _ in range(10): pass
        return "bottom"
    return deep(n - 1)

print(deep(20), hits)

def kb(n):
    if n == 0:
        signal.raise_signal(signal.SIGINT)
        for _ in range(100): pass
        return "not reached"
    return kb(n - 1)

def catcher():
    try:
        kb(5)
    except KeyboardInterrupt:
        return "KI caught"
print(catcher())

def kb_finally(log):
    try:
        kb(3)
    finally:
        log.append("finally")
log = []
try:
    kb_finally(log)
except KeyboardInterrupt:
    log.append("KI")
print(log)

def raising_handler(signum, frame):
    raise RuntimeError("from handler")
signal.signal(signal.SIGUSR2, raising_handler)
def trigger(n):
    if n == 0:
        os.kill(os.getpid(), signal.SIGUSR2)
        for _ in range(10): pass
        return "no"
    return trigger(n - 1) + "x"
try:
    trigger(10)
except RuntimeError as ex:
    print(ex)

def alarm_loop():
    got = []
    def h(s, f): got.append(f.f_code.co_name)
    old = signal.signal(signal.SIGALRM, h)
    signal.setitimer(signal.ITIMER_REAL, 0.01)
    def spin(n):
        if n == 0:
            return 1
        return spin(n - 1) + 1
    import time
    end = time.time() + 0.5
    while not got and time.time() < end:
        spin(30)
    signal.signal(signal.SIGALRM, old)
    return got[:1] and "alarm handled in function"
print(alarm_loop())

def after():
    return [i * 2 for i in range(5)]
print(after())
