import signal

calls = []
signal.signal(signal.SIGALRM, lambda sig, frame: calls.append(sig))
# The timers repeat: an alarm that fires before pause() is entered does not wake it, and a loaded
# machine can take that long to get there.
signal.setitimer(signal.ITIMER_REAL, 0.02, 0.02)
for i in range(20):
    signal.pause()
signal.setitimer(signal.ITIMER_REAL, 0)
print(len(calls) >= 20, calls[0] == signal.SIGALRM)

signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGUSR1])
n = len(calls)
signal.setitimer(signal.ITIMER_REAL, 0.05, 0.05)
signal.raise_signal(signal.SIGUSR1)
signal.pause()
signal.setitimer(signal.ITIMER_REAL, 0)
print(len(calls) > n, signal.SIGUSR1 in signal.sigpending())
