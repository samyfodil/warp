'use strict';
// internal/mime: MIMEType and MIMEParams as util exports them. Parsing (type, subtype, parameters,
// quoting, whitespace, case), the setters and their errors, params' lazy parse, its generators (and
// next, return and throw on them), toString and toJSON, the brand errors, the shapes, and the frames
// a user toString sees.
const { MIMEType, MIMEParams } = require('util');

const frames = (stack) => {
  const out = [];
  for (const l of String(stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out.push(f);
    if (f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const attempt = (label, fn) => {
  try {
    print(label, 'ok', fn());
  } catch (e) {
    print(label, 'threw', e.name, e.code, JSON.stringify(e.message), '|', frames(e.stack));
  }
};
const showType = (s) => attempt(JSON.stringify(s), () => {
  const m = new MIMEType(s);
  return JSON.stringify([m.type, m.subtype, m.essence, String(m), m.toJSON(), [...m.params]]);
});

for (const s of [
  'text/html', 'TEXT/HTML', ' \t\r\ntext/plain', 'text/plain \t', 'text/plain;charset=utf-8',
  'text/plain; charset="utf-8"', 'text/plain;charset=UTF-8;charset=ascii', 'text/plain;CHARSET=x',
  'text/plain;a=b;;c=d', 'text/plain;a;b=c', 'text/plain;a=', 'text/plain;a=""', 'text/plain;a="x\\"y"',
  'text/plain;a="x\\', 'text/plain;a="unterminated', 'text/plain;a="x"junk;b=c', 'text/plain;a=b c ;d=e',
  'text/plain;a=é', 'text/plain;a=Ā', 'text/plain;a b=c', 'text/plain; a=b ; c = d',
  'application/vnd.api+json', 'a/b;x="\\\\"', 'a/b;x="a;b"', 'a/b;é=1', 'a/b;=x',
  '', '/', 'text', 'text/', '/html', 'te xt/html', 'text/ht ml', 'text/htmlé', 'é/x',
  'text/html;', 'text/html ; a=1', 'x/y;a="b";a=c',
]) showType(s);

attempt('template conversion', () => String(new MIMEType({ toString() { return 'Image/PNG;Q=1'; } })));
attempt('toString throws', () => new MIMEType({ toString() { throw new Error('ts ' + frames(new Error().stack)); } }));
attempt('symbol', () => new MIMEType(Symbol('s')));
attempt('number', () => new MIMEType(5));

const m = new MIMEType('text/plain;a=1');
for (const [k, v] of [['type', 'IMAGE'], ['type', ''], ['type', 'a b'], ['type', 'x/'], ['subtype', 'PNG'],
  ['subtype', ''], ['subtype', 'é'], ['type', { toString() { return 'Video'; } }]]) {
  attempt(`set ${k}=${JSON.stringify(String(v))}`, () => { m[k] = v; return String(m); });
}
attempt('setter toString frames', () => { m.type = { toString() { throw new Error(frames(new Error().stack)); } }; });

const p = m.params;
print('params same', p === m.params, Object.getPrototypeOf(p) === MIMEParams.prototype);
attempt('get', () => JSON.stringify([p.get('a'), p.get('b'), p.has('a'), p.has('b')]));
attempt('set', () => { p.set('B', 'x y'); p.set('c', ''); p.set('d', '"q"\\'); return String(p); });
attempt('set name invalid', () => p.set('a b', 'x'));
attempt('set name empty', () => p.set('', 'x'));
attempt('set value invalid', () => p.set('e', 'Ā'));
attempt('set value newline', () => p.set('e', 'a\nb'));
attempt('set converts', () => { p.set({ toString() { return 'n'; } }, 12); return String(p); });
attempt('set name toString frames', () => p.set({ toString() { throw new Error(frames(new Error().stack)); } }, 'v'));
attempt('set value toString frames', () => p.set('v', { toString() { throw new Error(frames(new Error().stack)); } }));
attempt('delete', () => { p.delete('B'); p.delete('zz'); return String(p) + ' ' + String(m); });
attempt('toJSON', () => JSON.stringify({ m, p }));
attempt('keys', () => JSON.stringify([...p.keys()]));
attempt('values', () => JSON.stringify([...p.values()]));
attempt('entries', () => JSON.stringify([...p.entries()]));
attempt('iterator is entries', () => p[Symbol.iterator] === p.entries && MIMEParams.prototype.toJSON === MIMEParams.prototype.toString);

// The generators. Their methods' prototypes inherit from %GeneratorPrototype% (in warp through an
// object standing for it, docs/87), hence isPrototypeOf rather than identity.
const it = p.entries();
const genProto = Object.getPrototypeOf(function* () {}).prototype;
print('gen', Object.prototype.toString.call(it), Object.getPrototypeOf(it) === p.entries.prototype,
  genProto.isPrototypeOf(it), it[Symbol.iterator]() === it,
  typeof it.next, it.next.name, it.next.length);
print('gen next', JSON.stringify(it.next()), JSON.stringify(it.next('ignored')));
p.set('late', 'added');
print('gen sees set during iteration', JSON.stringify([...it]), JSON.stringify(it.next()));
const it2 = p.keys();
print('return at start', JSON.stringify(it2.return(7)), JSON.stringify(it2.next()));
const it3 = p.keys();
it3.next();
print('return mid', JSON.stringify(it3.return(8)), JSON.stringify(it3.next()));
const it4 = p.values();
attempt('throw at start', () => it4.throw(new Error('t1')));
print('after throw at start', JSON.stringify(it4.next()));
const it5 = p.values();
it5.next();
attempt('throw mid', () => it5.throw(new Error('t2')));
print('after throw mid', JSON.stringify(it5.next()));
const lazy = new MIMEType('a/b;x=1;y=2').params;
const it6 = lazy.keys();
lazy.delete('x');
print('parse at first next', JSON.stringify([...it6]));

// Brand checks.
const fake = {};
for (const name of ['get', 'has', 'delete', 'set', 'toString']) {
  attempt(`MIMEParams ${name} on {}`, () => MIMEParams.prototype[name].call(fake, 'a', 'b'));
}
for (const name of ['entries', 'keys', 'values']) {
  attempt(`MIMEParams ${name} on {}`, () => { const g = MIMEParams.prototype[name].call(fake); return g.next(); });
}
for (const name of ['type', 'subtype', 'essence', 'params']) {
  const d = Object.getOwnPropertyDescriptor(MIMEType.prototype, name);
  attempt(`MIMEType get ${name} on {}`, () => d.get.call(fake));
  if (d.set) attempt(`MIMEType set ${name} on {}`, () => d.set.call(fake, 'x'));
}
attempt('MIMEType toString on {}', () => MIMEType.prototype.toString.call(fake));
attempt('MIMEType call', () => MIMEType('a/b'));
attempt('MIMEParams call', () => MIMEParams());
attempt('new MIMEParams', () => { const q = new MIMEParams(); q.set('a', 'b'); return String(q) + ' ' + q.get('zz'); });
attempt('instantiateMimeParams gone', () => 'instantiateMimeParams' in MIMEParams);

// Shapes.
const shape = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const kind = 'value' in d ? (typeof d.value === 'function' ? `fn(${d.value.length})${d.value.prototype ? '+proto' : ''}` : typeof d.value) :
    `${d.get ? 'get' : ''}${d.set ? 'set' : ''}`;
  return `${String(k)}:${kind}:${d.writable ? 'w' : ''}${d.enumerable ? 'e' : ''}${d.configurable ? 'c' : ''}`;
}).join(' ');
print('MIMEType', MIMEType.name, MIMEType.length, shape(MIMEType));
print('MIMEType.prototype', shape(MIMEType.prototype));
print('MIMEParams', MIMEParams.name, MIMEParams.length, shape(MIMEParams));
print('MIMEParams.prototype', shape(MIMEParams.prototype));
print('generator functions', ['entries', 'keys', 'values'].map((n) => {
  const f = MIMEParams.prototype[n];
  return `${n} ${Object.getPrototypeOf(f) === Object.getPrototypeOf(function* () {})} ${shape(f.prototype)} ${genProto.isPrototypeOf(f.prototype)}`;
}).join(' | '));
print('accessor names', ['type', 'subtype', 'essence', 'params'].map((n) => {
  const d = Object.getOwnPropertyDescriptor(MIMEType.prototype, n);
  return `${d.get.name}/${d.set ? d.set.name : '-'}`;
}).join(' '));
print('inspect', require('util').inspect(new MIMEType('a/b;c=d')), require('util').inspect(new MIMEType('a/b;c=d').params));
