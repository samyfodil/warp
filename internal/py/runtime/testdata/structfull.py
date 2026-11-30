import struct, _struct
print([n for n in dir(_struct) if not n.startswith('__')], struct.error, struct.error.__mro__)
def t(f):
    try: print(repr(f()))
    except Exception as e: print(type(e).__name__ + ':', e)
for fmt in ['', 'i', '@i', '=i', '<i', '>i', '!i', 'ci', 'ic', 'xi', 'bhilqnNP', '<bhilq', '?e', '3s', '0s', '5p', '0p', 'iii', '2i2h', ' i', 'i ', ' <i', '<n', '<P', 'z', '3', 'i3', b'<h', 'é', '4x', 'q4', '1000000000000000000000x', '9223372036854775807x']:
    t(lambda: struct.calcsize(fmt))
for args in [('b', 127), ('b', 128), ('B', -1), ('B', 256), ('h', 2**15), ('<h', -2**15-1), ('H', 2**16), ('i', 2**31), ('<i', 2**31), ('I', -1), ('l', 2**63), ('<l', 2**31), ('q', 2**63), ('<Q', -1), ('n', 2**63), ('N', -1), ('P', -1), ('P', 2**64),
             ('i', 1.0), ('i', '1'), ('i', None), ('i', True), ('f', 'x'), ('f', 1e300), ('<e', 65520.0), ('<e', 65504.0), ('<e', 1e-8), ('e', float('nan')), ('d', 1), ('?', []), ('?', [1]), ('c', b'ab'), ('c', 'a'), ('c', bytearray(b'a')), ('s', 'abc'), ('3s', b'abcdef'), ('3s', bytearray(b'a')), ('5p', b'abcdefgh'), ('2p', b'abc'), ('1p', b'abc'), ('i',), ('i', 1, 2), ('x', ), ('2x', 1)]:
    t(lambda: struct.pack(*args))
class I:
    def __index__(self): return 7
class F:
    def __float__(self): return 2.5
t(lambda: struct.pack('<iHf', I(), I(), F()))
t(lambda: struct.pack('<i', F()))
t(lambda: struct.pack('<f', I()))
t(lambda: struct.unpack('<i', b'\x01\x00\x00'))
t(lambda: struct.unpack('<i', b'\x01\x00\x00\x00\x00'))
t(lambda: struct.unpack('<i', bytearray(b'\x01\x00\x00\x00')))
t(lambda: struct.unpack('<i', memoryview(b'\x01\x00\x00\x00')))
t(lambda: struct.unpack('<i', 'abcd'))
t(lambda: struct.unpack('<hh', b'\x01\x00\x02\x00'))
t(lambda: struct.unpack_from('<h', b'\x01\x00\x02\x00', 2))
t(lambda: struct.unpack_from('<h', b'\x01\x00\x02\x00', -2))
t(lambda: struct.unpack_from('<h', b'\x01\x00\x02\x00', -5))
t(lambda: struct.unpack_from('<h', b'\x01\x00\x02\x00', 3))
t(lambda: struct.unpack_from('<h', buffer=b'\x01\x00', offset=0))
t(lambda: struct.unpack_from('<h', b'\x01\x00', 1.0))
ba = bytearray(8)
t(lambda: struct.pack_into('<hh', ba, 2, 1, 2)); print(ba)
t(lambda: struct.pack_into('<hh', ba, 6, 1, 2))
t(lambda: struct.pack_into('<h', ba, -2, 9)); print(ba)
t(lambda: struct.pack_into('<h', ba, -9, 9))
t(lambda: struct.pack_into('<h', b'xx', 0, 1))
t(lambda: struct.pack_into('<h', ba))
t(lambda: struct.pack_into('<h', ba, 0))
t(lambda: struct.pack_into('<h'))
t(lambda: list(struct.iter_unpack('<h', b'\x01\x00\x02\x00')))
t(lambda: struct.iter_unpack('<h', b'\x01\x00\x02'))
t(lambda: struct.iter_unpack('', b''))
it = struct.iter_unpack('<h', b'\x01\x00\x02\x00'); print(type(it), it.__length_hint__(), next(it), it.__length_hint__())
s = struct.Struct('<hi'); print(s.format, s.size, s.pack(1, 2), s.unpack(s.pack(1, 2)), s.unpack_from(b'\x00' + s.pack(1, 2), 1), repr(s)[:16])
t(lambda: struct.Struct(1)); t(lambda: struct.Struct('z')); t(lambda: struct.Struct()); t(lambda: struct.Struct(format='<i').size)
s2 = struct.Struct(b'<h'); print(s2.format, type(s2.format))
t(lambda: setattr(s, 'size', 3)); t(lambda: setattr(s, 'format', 'i'))
class S(struct.Struct):
    def __init__(self, f): super().__init__(f); self.extra = 1
print(S('<i').size, S('<i').extra)
print(struct.unpack('<e', struct.pack('<e', 1.5)), struct.unpack('>?', b'\x02'), struct.unpack('3p', b'\x05ab'), struct.unpack('<2s', b'ab'), struct.unpack('@bxi', struct.pack('@bxi', 1, 2)))
print(struct.pack('@bi', 1, 2), struct.pack('=bi', 1, 2), struct.pack('@ib', 1, 2), struct.pack('@P', 5) == (5).to_bytes(8, 'little'))
t(lambda: struct.pack('i', 2**70))
t(lambda: struct.pack('<q', 2**70))
print(struct._clearcache(), struct.Struct('i').__sizeof__() > 0)
t(lambda: struct.pack())
t(lambda: struct.unpack('i'))
t(lambda: struct.calcsize())
import math
class F2:
    def __float__(self): return 2.25
class Bad:
    def __float__(self): return 1
print(math.sqrt(F2()), math.sqrt(I()))
t(lambda: math.sqrt(Bad()))
mv = memoryview(bytearray(4)).cast('B')
t(lambda: mv.__setitem__(0, 256)); t(lambda: mv.__setitem__(0, 'x')); mv[1] = 7; print(mv.tolist())


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
