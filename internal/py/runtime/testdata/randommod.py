import random

def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
random.seed(42)
print(random.random(), random.randint(1, 100), random.choice("abcdef"), random.sample(range(100), 5), random.uniform(1, 2))
r = random.Random("seed")
print(r.random(), r.getrandbits(70), r.randrange(10, 1000, 7), r.gauss(0, 1), r.choices("abc", k=5), r.betavariate(2, 3))
l = list(range(10)); random.seed(1.5); random.shuffle(l); print(l)
st = random.getstate(); a = random.random(); random.setstate(st); print(a == random.random())
print(random.Random(b"x").random(), random.Random(123456789012345678901234567890).random())
print(random.binomialvariate(10, 0.3), random.triangular(), random.expovariate(2))
