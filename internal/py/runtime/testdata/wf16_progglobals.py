# Global loads of the program's own code read the program's globals in machine code: rebinding,
# deleting and shadowing a name, a builtin the program later binds, globals() writes, and a copy of
# a function made for another globals dict.
import types


def one():
    return 1


def two():
    return 2


def read_f():
    return f()


f = one
acc = []
for i in range(200):
    acc.append(read_f())
    if i == 100:
        f = two
print(sum(acc))


def uses_len(x):
    return len(x)


total = 0
for i in range(150):
    total += uses_len("abc")
    if i == 70:
        def len(x):
            return 10
    if i == 120:
        del len
print(total)


counter = 0


def bump():
    return counter + 1


for i in range(200):
    counter = bump()
print(counter)

for i in range(100):
    globals()["counter"] = counter + 2
    counter = bump()
print(counter)


def gone():
    return missing_name


for i in range(100):
    missing_name = i
    gone()
del missing_name
try:
    gone()
except NameError as e:
    print("NameError", e)

other = types.FunctionType(bump.__code__, {"counter": 1000})
for i in range(100):
    r = other() + bump()
print(r)


def deep(n):
    if n == 0:
        return counter
    return deep(n - 1)


for i in range(100):
    r = deep(50)
print(r)
