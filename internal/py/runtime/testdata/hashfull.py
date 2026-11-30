import hashlib, _hashlib, _md5, _sha1, _sha2, _sha3, _blake2, hmac, io
for m in (_hashlib, _md5, _sha1, _sha2, _sha3, _blake2):
    print(m.__name__, sorted(n for n in dir(m) if not n.startswith('__')))
print(sorted(hashlib.algorithms_available), sorted(hashlib.algorithms_guaranteed))
h = hashlib.sha256(b'abc'); print(repr(h)[:30], type(h), h.name, h.digest_size, h.block_size, h.hexdigest())
print(type(hashlib.md5()), type(hashlib.sha3_256()), type(hashlib.shake_128()), type(hashlib.blake2b()), type(hashlib.new('md5')), type(hashlib.new('blake2b')))
print(repr(_md5.md5())[:20], type(_md5.md5()), type(_sha2.sha256()), type(_sha3.sha3_256()), type(_sha3.shake_128()))
print(_hashlib.HASHXOF.__mro__, _sha3.implementation)
def t(f):
    try: print(repr(f()))
    except Exception as e: print(type(e).__name__ + ':', e)
for name in sorted(hashlib.algorithms_available):
    if name.startswith('shake'):
        print(name, hashlib.new(name, b'abc').hexdigest(20), getattr(hashlib, name)(b'abc').hexdigest(5))
    else:
        h = hashlib.new(name, b'abc'); h.update(b'def'); c = h.copy(); c.update(b'g')
        print(name, h.hexdigest(), c.hexdigest()[:12], h.digest_size, h.block_size, h.name)
for name in ('md5', 'sha1', 'sha224', 'sha256', 'sha384', 'sha512'):
    m = {'md5': _md5, 'sha1': _sha1}.get(name, _sha2)
    o = getattr(m, name)(b'x' * 200); print(name, o.hexdigest()[:16], o.name, type(o).__name__)
for name in ('sha3_224', 'sha3_256', 'sha3_384', 'sha3_512', 'shake_128', 'shake_256'):
    o = getattr(_sha3, name)(b'q' * 300); print(name, o._capacity_bits, o._rate_bits, o._suffix, o.block_size, o.digest_size, (o.hexdigest(8) if 'shake' in name else o.hexdigest()[:16]))
t(lambda: hashlib.sha256('abc')); t(lambda: hashlib.new('nope')); t(lambda: hashlib.sha256(string=b'x').hexdigest()[:8])
t(lambda: hashlib.shake_128(b'x').digest()); t(lambda: hashlib.shake_128(b'x').hexdigest(4))
t(lambda: hashlib.pbkdf2_hmac('sha256', b'pw', b'salt', 1000, 16).hex()); t(lambda: hashlib.pbkdf2_hmac('sha512', b'pw', b'salt', 3).hex())
t(lambda: hashlib.scrypt(b'pw', salt=b's', n=16, r=1, p=1, dklen=16).hex()); t(lambda: hashlib.scrypt(b'password', salt=b'NaCl', n=1024, r=8, p=16, dklen=64).hex())
t(lambda: hashlib.blake2b(b'x', digest_size=16, key=b'k', salt=b's', person=b'p').hexdigest()); t(lambda: hashlib.blake2s(b'x', fanout=2, depth=3, leaf_size=5, node_offset=7, node_depth=1, inner_size=8, last_node=True).hexdigest())
t(lambda: hashlib.blake2b(b'a' * 1000).hexdigest()); t(lambda: hashlib.blake2s(b'a' * 1000, key=b'secret').hexdigest()); t(lambda: hashlib.blake2b(b'', digest_size=1).hexdigest())
for kw in [dict(digest_size=0), dict(salt=b'x'*17), dict(person=b'x'*17), dict(fanout=256), dict(fanout=-1), dict(depth=0), dict(leaf_size=2**32), dict(leaf_size=-1), dict(node_offset=2**64), dict(node_depth=256), dict(inner_size=65), dict(key=b'k'*65), dict(digest_size=1.5)]:
    print(kw, end=' '); t(lambda: _blake2.blake2b(**kw))
t(lambda: _blake2.blake2s(node_offset=2**48)); t(lambda: _blake2.blake2s(inner_size=33))
t(lambda: _md5.md5(data=b'a')); t(lambda: _sha3.sha3_256(data=b'a')); t(lambda: _md5.md5(1))
t(lambda: hmac.new(b'k', b'm', 'sha256').hexdigest()); t(lambda: hmac.digest(b'k', b'm', 'md5').hex()); t(lambda: hmac.new(b'k', b'm').hexdigest())
t(lambda: hmac.compare_digest(b'a', b'a')); t(lambda: hmac.compare_digest('a', b'a')); t(lambda: hmac.new(b'k', b'm', hashlib.sha1).name)
t(lambda: hmac.new(b'k' * 200, b'm', hashlib.sha3_256).hexdigest()); t(lambda: hmac.new(b'k', b'm', 'blake2b').hexdigest()[:16])
t(lambda: hashlib.file_digest(io.BytesIO(b'abc'), 'sha256').hexdigest()[:8])
c = hashlib.md5(b'a'); d = c.copy(); d.update(b'b'); print(c.hexdigest()[:8], d.hexdigest()[:8])
t(lambda: hashlib.md5(usedforsecurity=False).name)
t(lambda: _hashlib.HASH()); t(lambda: hashlib.sha256().update('x'))
t(lambda: hashlib.sha256(memoryview(b'abc')).hexdigest()[:8]); t(lambda: hashlib.sha256(bytearray(b'abc')).hexdigest()[:8])
t(lambda: _hashlib.new('SHA256').name); t(lambda: _hashlib.new('sha2-256').name); t(lambda: _hashlib.new('blake2b512').name); t(lambda: _hashlib.new('md5-sha1').hexdigest()[:8])
t(lambda: _hashlib.new('nope')); t(lambda: _hashlib.new(1))
for kw in [dict(n=16, r=1, p=1), dict(salt=b's', n=15, r=1, p=1), dict(salt=b's', n=16, r=0, p=1), dict(salt=b's', n=2**20, r=8, p=1), dict(salt=b's', n=16, r=1, p=1, dklen=0), dict(salt=b's', n=16, r=1, p=1, maxmem=-1)]:
    print(kw, end=' '); t(lambda: hashlib.scrypt(b'pw', **kw).hex()[:16])
t(lambda: hashlib.pbkdf2_hmac('sha1', b'p', b's', 0)); t(lambda: hashlib.pbkdf2_hmac('sha1', b'p', b's', 1, 0)); t(lambda: hashlib.pbkdf2_hmac('nope', b'p', b's', 1)); t(lambda: hashlib.pbkdf2_hmac('sha1', 'p', b's', 1))
t(lambda: _hashlib.hmac_new(b'k', b'm', 'nope')); t(lambda: _hashlib.hmac_new(b'k', b'm')); t(lambda: _hashlib.hmac_new(b'k', b'm', 'sha256').name)
t(lambda: _hashlib.hmac_digest(b'k', b'm', 'sha3_256').hex()[:8]); t(lambda: _hashlib.hmac_digest(b'k', b'm', 'shake_128')); t(lambda: _hashlib.hmac_new(b'k', None, 'md5').hexdigest()[:8])
t(lambda: _hashlib.compare_digest('a\xe9', 'a\xe9')); t(lambda: _hashlib.compare_digest(1, 1)); t(lambda: _hashlib.compare_digest(bytearray(b'a'), memoryview(b'a')))
for c in (_hashlib.HASH, _md5.MD5Type, _sha3.sha3_256, _blake2.blake2b):
    try:
        class Y(c): pass
        print(c, 'subclassable')
    except TypeError as e: print(e)
print(_blake2.blake2b.SALT_SIZE, _blake2.blake2s.MAX_DIGEST_SIZE, _blake2.BLAKE2S_PERSON_SIZE)
for n in ("ripemd160", "sm3"):
    print(n, hashlib.new(n, b"").hexdigest(), hashlib.new(n, b"a" * 1000).hexdigest(), hashlib.pbkdf2_hmac(n, b"p", b"s", 2).hex()[:16])
print(hashlib.pbkdf2_hmac("blake2b512", b"p", b"s", 2).hex()[:16])


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
