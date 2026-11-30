def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
b=bytearray(b'abcdef'); m=memoryview(b)
try: b.append(1)
except BufferError as e: print(e)
m.release(); b.append(1); print(b)
m=memoryview(b'abcdef'); print(m[1], m[1:3].tobytes(), m.format, m.itemsize, m.nbytes, m.readonly, m.ndim, m.shape, m.strides, len(m), m.tolist()[:2], m.hex(), m == b'abcdef', hash(m)==hash(b'abcdef'), m.obj)
c=memoryview(bytearray(b'\x01\x00\x02\x00')).cast('H'); print(c.tolist(), c.format, c.itemsize, c.nbytes, c.shape)
c[0]=7; print(c.obj)
print(memoryview(b'abcdef')[::2].tobytes(), memoryview(b'abcdef')[::-1].tolist()[:3])
try: memoryview(b'ab')[0]=1
except TypeError as e: print(e)
d=memoryview(b'abcdef').cast('B',(2,3)); print(d.shape, d.tolist(), d[1,2])
with memoryview(b'xy') as q: print(q[0])
try: q[0]
except ValueError as e: print(e)
try: memoryview('s')
except TypeError as e: print(e)
print(type(m).__name__, memoryview(b'ab') == memoryview(bytearray(b'ab')), list(memoryview(b'ab')), bytes(memoryview(b'ab')), bytearray(memoryview(b'ab')))
def temp(ba):
    return memoryview(ba)[0]
ba = bytearray(b'q')
print(temp(ba)); ba.append(2); print(ba)
mv2 = memoryview(bytearray(b'abcd'))
mv2[1:3] = b'XY'; print(mv2.obj, mv2.tolist())
print(repr(q).startswith('<released memory at'), b'-'.join([memoryview(b'a'), b'b']))
