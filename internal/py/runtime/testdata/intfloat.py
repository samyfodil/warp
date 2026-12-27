vals = [0.0, -0.0, 0.5, -0.5, 1.9999, -1.9999, 2.5, 1e15 + 0.5, -1e15 - 0.5, 9.007199254740993e15,
        4.611686018427388e18, 9.223372036854776e18, -9.223372036854776e18, 1e19, -1e19, 1.5e300, 5e-324]
acc = 0
for i in range(2000):
    for v in vals:
        acc += int(v) % 1000003
    acc += int(i / 7 * 3.3)
print(acc)
for v in vals:
    print(repr(v), int(v))
for bad in (float("inf"), float("-inf"), float("nan")):
    try:
        int(bad)
    except (OverflowError, ValueError) as e:
        print(type(e).__name__, e)
