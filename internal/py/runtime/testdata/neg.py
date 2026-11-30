def negs(x):
    return -x

def neg_loop(n):
    x = 4611686018427387903
    for i in range(n):
        x = -x
        x = x - 1
    return x

print(negs(5), negs(-5), negs(0), negs(2.5), negs(-4611686018427387904), negs(4611686018427387903))
print(neg_loop(3), neg_loop(4))
