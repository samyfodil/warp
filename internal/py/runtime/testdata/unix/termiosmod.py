import os, termios, tty
m, s = os.openpty()
a = termios.tcgetattr(s)
print(len(a), len(a[6]) == termios.NCCS, type(a[6][0]).__name__, type(a[4]).__name__)
termios.tcsetattr(s, termios.TCSANOW, a)
print(termios.tcgetattr(s) == a)
tty.setraw(s)
b = termios.tcgetattr(s)
print(b[3] & termios.ICANON, b[6][termios.VMIN], b[6][termios.VTIME], b[3] & termios.ECHO)
termios.tcsetattr(s, termios.TCSADRAIN, a)
b2 = termios.tcgetattr(s)
mask = termios.ICANON | termios.ECHO
print(b2[3] & mask == a[3] & mask, b2[6][termios.VINTR] == a[6][termios.VINTR])
termios.tcsetwinsize(s, (24, 80))
print(termios.tcgetwinsize(s))
termios.tcsetwinsize(s, [40, 132])
print(termios.tcgetwinsize(s))
termios.tcflush(s, termios.TCIOFLUSH)
termios.tcdrain(s)
termios.tcflow(s, termios.TCOON)
c = list(a)
c[4] = c[5] = termios.B9600
termios.tcsetattr(s, termios.TCSAFLUSH, c)
d = termios.tcgetattr(s)
print(d[4] == termios.B9600, d[5] == termios.B9600)
r, w = os.pipe()
for f in (lambda: termios.tcgetattr(r), lambda: termios.tcsetattr(s, 99, a), lambda: termios.tcsetattr(s, 0, a[:6]),
          lambda: termios.tcsetattr(s, 0, a[:6] + [a[6][:3]]), lambda: termios.tcsetattr(s, 0, a[:6] + [[1.5] * termios.NCCS]),
          lambda: termios.tcsetwinsize(s, (1, 2, 3)), lambda: termios.tcsetwinsize(s, (70000, 1)), lambda: termios.tcgetattr(-1),
          lambda: termios.tcgetattr("x"), lambda: termios.tcgetattr(), lambda: termios.tcsetattr(s), lambda: termios.tcflush(s, 99)):
    try:
        print(f())
    except Exception as e:
        print(type(e).__name__, str(e).replace(str(termios.NCCS), "NCCS"))
print(issubclass(termios.error, Exception), termios.error.__module__)
print(os.get_inheritable(m), os.get_inheritable(s), os.isatty(s), os.ttyname(s).startswith("/dev/"))
try:
    os.ttyname(r)
except OSError as e:
    print(type(e).__name__, e.errno)
os.write(m, b"hi\n")
print(os.read(s, 10))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
