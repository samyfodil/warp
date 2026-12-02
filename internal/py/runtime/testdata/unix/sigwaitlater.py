import signal
import threading
import time

signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGALRM, signal.SIGUSR1])
signal.setitimer(signal.ITIMER_REAL, 0.05)
print(signal.sigwait([signal.SIGALRM]) == signal.SIGALRM)

main = threading.get_ident()


def later():
    time.sleep(0.05)
    signal.pthread_kill(main, signal.SIGUSR1)


t = threading.Thread(target=later)
t.start()
print(signal.sigwait([signal.SIGUSR1]) == signal.SIGUSR1)
t.join()

signal.setitimer(signal.ITIMER_REAL, 0.05)
info = signal.sigtimedwait([signal.SIGALRM], 5)
print(info.si_signo == signal.SIGALRM)
print(signal.sigtimedwait([signal.SIGALRM], 0.05))
signal.setitimer(signal.ITIMER_REAL, 0.05)
print(signal.sigwaitinfo([signal.SIGALRM]).si_signo == signal.SIGALRM)
print(signal.sigpending())
