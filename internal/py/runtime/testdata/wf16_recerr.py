import sys

def rec(n):
    return rec(n + 1) + 1

def rec_count(box):
    box[0] += 1
    return rec_count(box)

def try_rec():
    try:
        rec(0)
    except RecursionError as ex:
        return type(ex).__name__

print(try_rec())
for limit in (150, 400, 1000):
    sys.setrecursionlimit(limit)
    box = [0]
    try:
        rec_count(box)
    except RecursionError:
        d = box[0]
        print(limit, limit - 60 <= d <= limit, "ok")
sys.setrecursionlimit(1000)

def f1(n):
    return f2(n)
def f2(n):
    return f3(n)
def f3(n):
    if n == 0:
        return 0
    return f1(n - 1) + 1

print(f1(100))
try:
    f1(5000)
except RecursionError:
    print("mutual recursion error")
print(f1(50))

def rec_finally(box, n):
    try:
        return rec_finally(box, n + 1)
    finally:
        box[0] += 1

box = [0]
try:
    rec_finally(box, 0)
except RecursionError:
    print("finally ran", box[0] > 100)

class R:
    def __call__(self, n):
        return self(n + 1)
    def __getattr__(self, name):
        return getattr(self, name + "x")

try:
    R()(0)
except RecursionError:
    print("call rec")
try:
    R().foo
except RecursionError:
    print("getattr rec")

def rec_catch(n):
    try:
        return rec_catch(n + 1)
    except RecursionError:
        return n

r = rec_catch(0)
print(r > 100)
for i in range(3):
    try:
        rec(0)
    except RecursionError:
        print("again", i)
print(f1(30))

def deep_then_ok(n):
    if n == 0:
        return "bottom"
    return deep_then_ok(n - 1)
sys.setrecursionlimit(300)
print(deep_then_ok(200))
try:
    deep_then_ok(400)
except RecursionError as ex:
    print("limit 300 exceeded")
sys.setrecursionlimit(1000)
print(deep_then_ok(900))
