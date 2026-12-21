// Under --pending-deprecation, the randomBytes aliases settle as randomBytes deprecated (DEP0115):
// one function per alias, each warning on its first call, the code once.
const crypto = require('crypto');

process.on('warning', (w) => print('warning', w.name, w.code, w.message));

const prng = crypto.prng;
print('prng', prng === crypto.randomBytes, typeof prng, prng.name, prng.length, crypto.prng === prng);
print('prng bytes', prng(4).length);
const rng = crypto.rng;
print('rng', rng === prng, rng(2).length);
const pseudo = crypto.pseudoRandomBytes;
print('pseudo', pseudo === crypto.randomBytes, pseudo(1).length);
crypto.randomBytes(1);
print('done');
