import signal

calls = []
signal.signal(signal.SIGALRM, lambda sig, frame: calls.append(sig))
for i in range(20):
    signal.setitimer(signal.ITIMER_REAL, 0.02)
    signal.pause()
print(len(calls), calls[0] == signal.SIGALRM)

signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGUSR1])
signal.setitimer(signal.ITIMER_REAL, 0.05)
signal.raise_signal(signal.SIGUSR1)
signal.pause()
print(len(calls), signal.SIGUSR1 in signal.sigpending())
