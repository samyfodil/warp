# _thread.interrupt_main is PyErr_SetInterruptEx: the signal arrives as if the system sent it, unless
# its handler is SIG_IGN or SIG_DFL; PyArg_ParseTuple's "|i:signum" names the function signum. No
# system signal is sent: the mask does not hold it, sigpending does not see it, and a blocked lock
# acquire is not interrupted: it takes the lock, and the interrupt lands once the call returned.
import _thread
import signal
import threading
import time
def t(f):
    try:
        print(repr(f()))
    except KeyboardInterrupt:
        print("KeyboardInterrupt")
    except Exception as e:
        print(type(e).__name__, e)
t(lambda: _thread.interrupt_main())
t(lambda: _thread.interrupt_main(1, 2))
t(lambda: _thread.interrupt_main(0))
t(lambda: _thread.interrupt_main(1000))
t(lambda: _thread.interrupt_main("2"))
got = []
signal.signal(signal.SIGTERM, lambda s, f: got.append(s))
t(lambda: _thread.interrupt_main(signal.SIGTERM))
print(got == [signal.SIGTERM])
signal.signal(signal.SIGTERM, signal.SIG_IGN)
t(lambda: _thread.interrupt_main(signal.SIGTERM))
signal.signal(signal.SIGTERM, signal.SIG_DFL)
t(lambda: _thread.interrupt_main(signal.SIGTERM))
signal.pthread_sigmask(signal.SIG_BLOCK, {signal.SIGINT})
t(lambda: _thread.interrupt_main())
print(signal.sigpending())
signal.pthread_sigmask(signal.SIG_UNBLOCK, {signal.SIGINT})
lk = threading.Lock()
lk.acquire()
stage = "start"


def helper():
    time.sleep(0.5)
    _thread.interrupt_main()
    lk.release()


th = threading.Thread(target=helper)
th.start()
try:
    stage = "waiting"
    lk.acquire()
    print("not interrupted")
except KeyboardInterrupt:
    print("interrupted", stage, lk.locked())
th.join()


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
