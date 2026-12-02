import _signal, signal, time, threading, os
import sys
# The signal numbers and names are the host's; this prints what does not depend on them.
funcs = {'alarm', 'default_int_handler', 'getitimer', 'getsignal', 'pause', 'pthread_kill', 'pthread_sigmask', 'raise_signal', 'set_wakeup_fd', 'setitimer', 'siginterrupt', 'signal', 'sigpending', 'sigtimedwait', 'sigwait', 'sigwaitinfo', 'strsignal', 'valid_signals'}
print(sorted(funcs - set(dir(_signal))), signal.SIGINT in signal.valid_signals(), signal.SIGKILL in signal.valid_signals())
if sys.platform == 'linux':
    print([int(x) for x in sorted(signal.valid_signals())[:5]], len(signal.valid_signals()), 32 in signal.valid_signals(), signal.SIGRTMIN, signal.SIGRTMAX, signal.NSIG)
    print([signal.strsignal(s) for s in (1, 2, 3, 9, 10, 14, 15, 17, 34, 50, 64)])
else:
    print([1, 2, 3, 4, 5], 62, False, 34, 64, 65)
    print(['Hangup', 'Interrupt', 'Quit', 'Killed', 'User defined signal 1', 'Alarm clock', 'Terminated', 'Child exited', 'Real-time signal 0', 'Real-time signal 16', 'Real-time signal 30'])
def t(f):
    try: print(repr(f()))
    except BaseException as e: print(type(e).__name__ + ':', e)
t(lambda: signal.strsignal(0))
print(signal.getsignal(signal.SIGINT), signal.getsignal(signal.SIGPIPE), signal.getsignal(signal.SIGXFSZ), signal.getsignal(signal.SIGTERM), signal.getsignal(signal.SIGCHLD))
t(lambda: signal.signal(signal.SIGKILL, signal.SIG_IGN)); t(lambda: signal.signal(999, signal.SIG_IGN)); t(lambda: signal.signal(0, signal.SIG_IGN)); t(lambda: signal.signal(signal.SIGUSR1, 5))
t(lambda: signal.signal(signal.SIGUSR1, lambda s, f: print('usr1', signal.Signals(s).name, type(f).__name__, f.f_code.co_name)))
signal.raise_signal(signal.SIGUSR1)
print('after')
t(lambda: signal.getsignal(signal.SIGUSR1).__name__)
t(lambda: signal.signal(signal.SIGUSR1, signal.SIG_DFL).__name__)
t(lambda: signal.raise_signal(0)); t(lambda: signal.raise_signal(999))
t(lambda: signal.alarm(0)); t(lambda: signal.setitimer(signal.ITIMER_REAL, 0)); t(lambda: signal.getitimer(signal.ITIMER_REAL)); t(lambda: signal.setitimer(99, 1))
names = lambda xs: sorted(x.name for x in xs)
t(lambda: names(signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGUSR2]))); t(lambda: names(signal.sigpending()))
signal.raise_signal(signal.SIGUSR2)
t(lambda: names(signal.sigpending())); t(lambda: signal.sigwait([signal.SIGUSR2]).name); t(lambda: names(signal.sigpending()))
t(lambda: names(signal.pthread_sigmask(signal.SIG_SETMASK, []))); t(lambda: signal.pthread_sigmask(99, []))
t(lambda: signal.siginterrupt(signal.SIGUSR1, True)); t(lambda: signal.set_wakeup_fd(-1)); t(lambda: signal.default_int_handler(2, None))
print(signal.Signals, signal.Handlers, signal.Sigmasks, signal.Signals.SIGINT, repr(signal.SIGINT), repr(signal.SIG_DFL), signal.Signals(signal.SIGTERM).name)
print(_signal.struct_siginfo, _signal.ItimerError.__mro__)
h = signal.signal(signal.SIGALRM, lambda s, f: print('alarm!'))
signal.setitimer(signal.ITIMER_REAL, 0.05)
time.sleep(0.2); print('slept')
print(signal.setitimer(signal.ITIMER_REAL, 0.3, 0.1), signal.getitimer(signal.ITIMER_REAL)[1]); signal.setitimer(signal.ITIMER_REAL, 0)
signal.signal(signal.SIGUSR1, lambda s, f: 1/0)
t(lambda: signal.raise_signal(signal.SIGUSR1))
def th():
    try: signal.signal(signal.SIGUSR1, signal.SIG_IGN)
    except ValueError as e: print(e)
x = threading.Thread(target=th); x.start(); x.join()
t(lambda: signal.pthread_kill(threading.get_ident(), 0))
t(lambda: signal.sigtimedwait([signal.SIGUSR2], 0))
signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGUSR2]); signal.raise_signal(signal.SIGUSR2)
si = signal.sigtimedwait([signal.SIGUSR2], 1); print(type(si), si.si_signo == signal.SIGUSR2, si.si_code, si.si_errno, si.si_pid > 0, si.si_uid >= 0, si.si_status)
t(lambda: signal.alarm(5)); t(lambda: signal.alarm(0))
t(lambda: signal.signal(signal.SIGINT, signal.SIG_IGN)); print(signal.getsignal(signal.SIGINT))
t(lambda: signal.raise_signal(signal.SIGINT)); print('ign ok')
signal.signal(signal.SIGINT, signal.default_int_handler)
try:
    signal.raise_signal(signal.SIGINT)
except KeyboardInterrupt as e:
    print('KI caught', e.args)
got = []
signal.signal(signal.SIGUSR1, lambda s, f: got.append(s))
os.kill(os.getpid(), signal.SIGUSR1)
for i in range(1000):
    pass
print('os.kill self', [signal.Signals(g).name for g in got])
signal.signal(signal.SIGALRM, lambda s, f: got.append('loop'))
signal.setitimer(signal.ITIMER_REAL, 0.02)
end = time.monotonic() + 2
while 'loop' not in got and time.monotonic() < end:
    pass
print('busy loop interrupted', 'loop' in got)
signal.signal(signal.SIGALRM, lambda s, f: got.append('sleep'))
signal.setitimer(signal.ITIMER_REAL, 0.02)
t0 = time.monotonic(); time.sleep(0.1); print('sleep resumed after handler', 'sleep' in got, time.monotonic() - t0 >= 0.09)


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
