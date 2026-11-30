import os
st = os.stat("/dev/null")
print(os.major(st.st_rdev), os.minor(st.st_rdev), os.makedev(os.major(st.st_rdev), os.minor(st.st_rdev)) == st.st_rdev)
for a in (0, 2**40 + 5, 0xfffff00000000abc, 0xfff12345):
    print(os.major(a), os.minor(a))
print(os.makedev(4095, 255), os.makedev(4096, 256), os.makedev(2**31 - 1, 2**31 - 1), os.makedev(-1, -1))
for f in (lambda: os.major(-1), lambda: os.major(2**64), lambda: os.major(1.5), lambda: os.makedev(2**31, 0), lambda: os.major(True)):
    try:
        print(f())
    except Exception as e:
        print(type(e).__name__, e)

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
