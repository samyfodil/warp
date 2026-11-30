# A slice that is not a subscript's whole index is a slice object (BUILD_SLICE): a[1:2, 3] in loads,
# stores and deletes; and a slice's hash, which is tuplehash's rounds without the length.
class K:
    def __getitem__(self, k):
        return k
    def __setitem__(self, k, v):
        print("set", k, v)
    def __delitem__(self, k):
        print("del", k)
k = K()
print(k[1:2, 3])
print(k[::2, ..., 1:])
print(k[:, :])
print(k[1:2:3,])
print(k[(1, 2):(3, 4), 5])
k[1:2, 3] = "v"
del k[:, 0]
x = 5
print(k[x - 1:x + 1, -1:])
print(k[k[1:2, 3], 4:])
print(slice(1, 2) == k[1:2, 0][0], hash(k[1:2,][0]))
print(hash((1, 2)), hash(()), hash((None,)), hash(slice(None)), hash(slice(1, 2, 3)), hash(slice(-1, None, 2)))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
