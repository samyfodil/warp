# A signal the program sends itself with os.kill runs its handler before the next instruction, inside
# the try around the call (unittest's test_break delegates SIGINT this way).
import os, signal, unittest
for rep in range(3):
    try:
        os.kill(os.getpid(), signal.SIGINT)
    except KeyboardInterrupt:
        print("caught in try", rep)
    else:
        print("not raised")
got = []
signal.signal(signal.SIGUSR1, lambda s, f: got.append(s))
os.kill(os.getpid(), signal.SIGUSR1)
print("after kill", got == [signal.SIGUSR1])
unittest.installHandler()
handler = signal.getsignal(signal.SIGINT)
def new_handler(frame, signum):
    handler(frame, signum)
signal.signal(signal.SIGINT, new_handler)
try:
    os.kill(os.getpid(), signal.SIGINT)
except KeyboardInterrupt:
    print("delegated handler raised")
else:
    print("delegated handler did not raise")


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
