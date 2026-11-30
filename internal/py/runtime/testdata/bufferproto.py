import array
a=array.array('i',[1,2])
for fl in (0, 4, 284, 1, 24):
  m=a.__buffer__(fl); print(fl, m.format, m.itemsize, m.shape, m.strides, m.readonly, m.obj is a, m.tolist())
for o in (b'ab', bytearray(b'ab'), memoryview(b'ab'), memoryview(b'abcd').cast('B', (2, 2)), memoryview(b'abcd')[::2], memoryview(array.array('h', [1, 2]))):
  for fl in (0, 1, 4, 8, 0x18, 0x38, 0x58, 0x98, 284):
    try:
      m=o.__buffer__(fl); print(type(o).__name__, fl, m.format, m.itemsize, m.shape, m.strides, m.readonly, m.obj is o, m.tolist())
    except Exception as e: print(type(o).__name__, fl, type(e).__name__, e)
m=memoryview(b'ab'); m2=m.__buffer__(0)
try: m.release()
except Exception as e: print(type(e).__name__, e)
print(memoryview(m2).obj is m)
m2.release(); m.release(); print('ok')
m=memoryview(b'ab'); m2=m.__buffer__(0); del m2; m.release(); print('ok2')
m=memoryview(b'ab'); m2=m.__buffer__(0)
try:
  with m: pass
except Exception as e: print(type(e).__name__, e)
print(m.__release_buffer__(m2), repr(m2).startswith('<released'))
for f in (lambda: b''.__buffer__(1,2), lambda: bytearray().__release_buffer__(), lambda: bytearray().__release_buffer__(1,2), lambda: b''.__buffer__('x'), lambda: b''.__buffer__(2**70), lambda: b''.__buffer__(2**40), lambda: bytearray().__release_buffer__(memoryview(b'')), lambda: type(m.__buffer__(0)).__name__):
  try: print(f())
  except Exception as e: print(type(e).__name__, repr(str(e)))
ba = bytearray(b'xy'); v = ba.__buffer__(0)
try: ba.append(1)
except Exception as e: print(type(e).__name__, e)
ba.__release_buffer__(v); ba.append(1); print(ba)


def asum(a):
    s = 0
    for i in range(len(a)):
        s += a[i]
    return s


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


import array as _array
print(asum(_array.array("i", range(10))), triangle(10))
