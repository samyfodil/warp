def mix15(n):
    t = 0
    for i in range(n):
        t += i * 47 % 19
    return t


print(mix15(64))

import fnmatch, shlex, pprint, queue, warnings, weakref, secrets, uuid, hmac, hashlib, gc, os, sys

print(fnmatch.translate('*.py'), fnmatch.translate('a*b*c'), fnmatch.translate('[!a-c]?'), fnmatch.translate('[]x'))
print(fnmatch.fnmatch('foo.py', '*.py'), fnmatch.fnmatch('foo.pyc', '*.py'), fnmatch.filter(['a.c', 'b.h', 'c.c'], '*.c'))
print(fnmatch.fnmatchcase('Ab', 'a*'), fnmatch.fnmatch('x[y', 'x[y'), fnmatch.fnmatch('a-b', 'a[--]b'))

print(shlex.split("a 'b c' d\\ e"), shlex.split('x "y \\"z\\"" # c', comments=True), shlex.split("a#b c"))
print(shlex.quote('it s'), shlex.quote(''), shlex.quote('safe-1.txt'), shlex.quote("a'b"), shlex.join(['ls', '-l', 'my file']))
lex = shlex.shlex("a = b + 'c d'")
print(list(lex))
lex = shlex.shlex("ls|wc -l && echo hi", punctuation_chars=True)
print(list(lex))
try:
    shlex.split("'open")
except ValueError as e:
    print(e)

data = {'zeta': list(range(30)), 'alpha': {'nested': ('x' * 30, 'y' * 30, 'z' * 30)}, 'mid': {3, 1, 2}}
pprint.pprint(data)
pprint.pprint(data, width=40, indent=2)
pprint.pprint(list(range(40)), compact=True)
pprint.pprint({'b': 1, 'a': 2}, sort_dicts=False)
pprint.pprint('lorem ipsum dolor sit amet ' * 5, width=40)
pprint.pprint([[1, [2, [3, [4]]]]], depth=2)
pprint.pprint(frozenset(range(25)))
print(pprint.pformat((1,)), pprint.saferepr([1, {'a': 2}]), pprint.isreadable([1]), pprint.isreadable(object()))
r = [1]
r.append(r)
print(pprint.isrecursive(r))
pprint.pprint(b'abcdefgh' * 12)
pprint.pp({'b': 1, 'a': [1, 2]})

q = queue.Queue(2)
q.put(1); q.put(2)
print(q.full(), q.qsize(), q.get(), q.get(), q.empty())
try:
    q.get_nowait()
except queue.Empty:
    print('Empty')
q.put(1); q.put(2)
try:
    q.put(3, block=False)
except queue.Full:
    print('Full')
pq = queue.PriorityQueue()
for x in [5, 1, 4]:
    pq.put(x)
print([pq.get() for _ in range(3)])
lq = queue.LifoQueue()
for x in 'abc':
    lq.put(x)
print([lq.get() for _ in range(3)])
sq = queue.SimpleQueue()
sq.put(7)
print(sq.qsize(), sq.get(), sq.empty())

with warnings.catch_warnings(record=True) as w:
    warnings.simplefilter('always')
    warnings.warn('first')
    warnings.warn('second', DeprecationWarning)
    warnings.warn(RuntimeWarning('third'))
    print(len(w), [str(m.message) for m in w], [m.category.__name__ for m in w])
with warnings.catch_warnings():
    warnings.simplefilter('error')
    try:
        warnings.warn('boom', UserWarning)
    except UserWarning as e:
        print('raised', e)
with warnings.catch_warnings(record=True) as w:
    warnings.simplefilter('ignore')
    warnings.warn('hidden')
    print(len(w))
with warnings.catch_warnings(record=True) as w:
    warnings.simplefilter('default')
    for i in range(3):
        warnings.warn('dup')
    print(len(w))
with warnings.catch_warnings(record=True) as w:
    warnings.filterwarnings('ignore', message='skip')
    warnings.warn('skip me')
    warnings.warn('keep me')
    print([str(m.message) for m in w])
print(warnings.formatwarning('msg', UserWarning, 'f.py', 3))
try:
    warnings.simplefilter('bogus')
except AssertionError as e:
    print(e)

class Obj:
    pass
o = Obj()
ref = weakref.ref(o)
p = weakref.proxy(o)
p.attr = 5
print(ref() is o, p is o, weakref.getweakrefcount(o), o.attr, p.attr, weakref.proxy(len)([1, 2]))
wd = weakref.WeakValueDictionary()
wd['k'] = o
print(wd['k'] is o, len(wd))
calls = []
f = weakref.finalize(o, calls.append, 'done')
print(f.alive)
f()
print(calls, f.alive, f())

print(len(secrets.token_bytes(16)), len(secrets.token_hex(8)), len(secrets.token_urlsafe(9)), len(secrets.token_bytes()))
print(0 <= secrets.randbelow(10) < 10, secrets.choice('aaa'), secrets.randbits(0), 0 <= secrets.randbits(5) < 32)
print(secrets.compare_digest(b'abc', b'abc'), secrets.compare_digest('abc', 'abd'))
print(len(os.urandom(5)), type(os.urandom(0)))

print(hmac.new(b'key', b'msg', 'sha256').hexdigest())
print(hmac.new(b'k' * 100, b'msg', hashlib.md5).hexdigest(), hmac.digest(b'key', b'msg', 'sha1').hex())
h = hmac.new(b'key', digestmod='sha256')
h.update(b'ms')
h2 = h.copy()
h2.update(b'g')
print(h2.hexdigest() == hmac.new(b'key', b'msg', 'sha256').hexdigest(), h.name, h.digest_size, h.block_size)
try:
    hmac.new(b'key')
except TypeError as e:
    print(e)

u = uuid.UUID('12345678-1234-5678-1234-567812345678')
print(u, repr(u), u.hex, u.int, u.version, u.variant, u.urn)
print(u.fields, u.bytes, u.bytes_le, u.time_low, u.node)
print(uuid.uuid3(uuid.NAMESPACE_DNS, 'python.org'), uuid.uuid5(uuid.NAMESPACE_DNS, 'python.org'))
u4 = uuid.uuid4()
print(u4.version, u4.variant, len(str(u4)), uuid.UUID(str(u4)) == u4, uuid.UUID(bytes=u4.bytes) == u4)
u1 = uuid.uuid1()
print(u1.version, uuid.UUID('{12345678-1234-5678-1234-567812345678}') == u, uuid.UUID(int=5) < uuid.UUID(int=6))
print(uuid.UUID(fields=u.fields) == u, uuid.UUID(bytes_le=u.bytes_le) == u, hash(u) == hash(uuid.UUID(u.hex)))
try:
    u.int = 3
except TypeError as e:
    print(e)
try:
    uuid.UUID('xyz')
except ValueError as e:
    print(e)

print(gc.collect() >= 0, gc.isenabled())
gc.disable()
print(gc.isenabled())
gc.enable()
print(gc.isenabled(), gc.is_tracked(1), gc.is_tracked([]))
print('fnmatch' in sys.modules, 'os' in sys.modules, 'nonexistent' in sys.modules, sys.modules['uuid'] is uuid)
