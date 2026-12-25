'use strict';
// internal/data_url: dataURLProcessor over data: URLs (the MIME type's whitespace, base64 and its
// failures, percent-decoding, fragments, a MIME type it cannot parse), the reads it makes of a
// URL-like object and their order, the TextEncoder and Buffer.from calls a patch sees, the
// percent-decoding of what a patched encode returns, and the frames each step's throw has. Under
// node it runs with --expose-internals; warp's test hands it the module.
const { dataURLProcessor } = globalThis.dataURLModule ?? require('internal/data_url');
const { TextEncoder } = require('util');

// The frames from the first of node's after skip of this file's, up to the next of this file's.
const frames = (stack, skip = 0) => {
  const out = [];
  for (const l of String(stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    if (f.includes('<file>') && skip > 0) {
      skip--;
      continue;
    }
    out.push(f);
    if (f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const show = (r) => {
  if (r === 'failure') return 'failure';
  const b = r.body;
  return JSON.stringify([Object.keys(r), String(r.mimeType), r.mimeType.constructor.name, b.constructor.name,
    b.length, Buffer.from(b).toString('hex'), b.byteOffset === 0 ? b.buffer.byteLength : 'offset']);
};
const attempt = (label, fn) => {
  try {
    print(label, 'ok', fn());
  } catch (e) {
    print(label, 'threw', e.name, e.code, JSON.stringify(String(e.message).split('\n')[0]), '|', frames(e.stack));
  }
};

for (const s of [
  'data:,Hello%2C%20World%21', 'data:text/plain;base64,SGVsbG8=', 'data:;base64,SGVsbG8',
  'data:text/html,<h1>x</h1>#frag', 'data:,a#', 'data:,', 'data:', 'data:text/plain',
  'data: text/plain ;charset=utf-8 ,x', 'data:foo,x', 'data:;charset=utf-8,x', 'data:;base64,SGV sbG8=',
  'data:,%zz%4%41%4g%', 'data:,é€', 'data:text/plain;  base64,SGk=', 'data:text/plain;BASE64,SGk=',
  'data:text/plain;base64 ,SGk=', 'data:;base64,=', 'data:;base64,ab=c', 'data:;base64,YQ',
  'data:;base64,YQ===', 'data:;base64,YQ==', 'data:;base64,Y Q = =', 'data:;base64,%59%51',
  'data:;base64,Y\tQ\n=\f=', 'data:application/json;base64,eyJhIjoxfQ', 'data:text/plain;charset=x;base64,SGk',
  'data:;base64', 'data:x/y;base64,', 'data:;,x', 'data:%20,x', 'data:,%E2%82%AC%ff',
]) attempt(JSON.stringify(s), () => show(dataURLProcessor(new URL(s))));

attempt('long base64', () => {
  const r = dataURLProcessor(new URL(`data:;base64,${Buffer.alloc(70000, 7).toString('base64')}`));
  return JSON.stringify([String(r.mimeType), r.body.length, r.body[0], r.body[69999]]);
});

// A URL-like object: what is read, in what order.
const reads = [];
const like = (href, hash) => ({
  get protocol() { reads.push('protocol'); return 'data:'; },
  get href() { reads.push('href'); return href; },
  get hash() { reads.push('hash'); return hash; },
});
attempt('like', () => show(dataURLProcessor(like('data:,a#b', '#b'))));
print('reads', reads.join(','));
reads.length = 0;
attempt('like empty hash with #', () => show(dataURLProcessor(like('data:,ab#', ''))));
attempt('like hash with length', () => show(dataURLProcessor(like('data:,abcd', { length: 2 }))));
print('reads', reads.join(','));
attempt('not data', () => dataURLProcessor({ protocol: 'http:' }));

// Throws at each step.
const thrower = (name) => ({
  protocol: 'data:', href: 'data:,x', hash: '',
  get [name]() { throw new Error(`${name}: ${frames(new Error().stack, 1)}`); },
});
for (const name of ['protocol', 'href', 'hash']) attempt(`${name} throws`, () => dataURLProcessor(thrower(name)));
attempt('hash.length throws', () => dataURLProcessor({
  protocol: 'data:', href: 'data:,x', hash: { get length() { throw new Error(frames(new Error().stack, 1)); } },
}));

// TextEncoder's encode, as it is when called.
const encode = TextEncoder.prototype.encode;
try {
  TextEncoder.prototype.encode = function (s) {
    print('encode', JSON.stringify(s), this instanceof TextEncoder);
    return encode.call(this, s);
  };
  attempt('patched encode', () => show(dataURLProcessor(new URL('data:,a%41'))));
  TextEncoder.prototype.encode = () => { throw new Error(frames(new Error().stack, 1)); };
  attempt('encode throws', () => dataURLProcessor(new URL('data:,a')));
  TextEncoder.prototype.encode = () => [0x25, 0x34, 0x31, 0x62, 0x25, 0x7a, 300, -1];
  attempt('encode array', () => show(dataURLProcessor(new URL('data:,a'))));
  TextEncoder.prototype.encode = () => ({ length: 3, 0: '%', 1: '4', 2: { valueOf() { return 0x41; } } });
  attempt('encode array-like', () => show(dataURLProcessor(new URL('data:,a'))));
  TextEncoder.prototype.encode = () => ({ length: 2, 0: 0x25, 1: { valueOf() { throw new Error(frames(new Error().stack, 1)); } } });
  attempt('encode element valueOf throws', () => dataURLProcessor(new URL('data:,a')));
  TextEncoder.prototype.encode = () => ({ get length() { throw new Error(frames(new Error().stack, 1)); } });
  attempt('encode length throws', () => dataURLProcessor(new URL('data:,a')));
} finally {
  TextEncoder.prototype.encode = encode;
}

// Buffer.from, as it is when called.
const from = Buffer.from;
try {
  Buffer.from = function (...args) {
    print('Buffer.from', JSON.stringify(args), this === Buffer);
    return from.apply(this, args);
  };
  attempt('patched Buffer.from', () => show(dataURLProcessor(new URL('data:;base64,SG k='))));
  Buffer.from = () => { throw new Error(frames(new Error().stack, 1)); };
  attempt('Buffer.from throws', () => dataURLProcessor(new URL('data:;base64,SGk=')));
} finally {
  Buffer.from = from;
}
