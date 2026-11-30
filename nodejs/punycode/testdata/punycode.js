// punycode against node: RFC 3492's sample strings both ways, domains and email addresses, the
// separators, errors (which label's wins), ucs2 helpers, odd inputs, and the module's shape.
const punycode = require('punycode');
const show = (v) => JSON.stringify(v);
print(Object.keys(punycode).join(), punycode.version, Object.keys(punycode.ucs2).join());
for (const [k, f] of [...Object.entries(punycode).filter(([, v]) => typeof v === 'function'), ...Object.entries(punycode.ucs2).map(([k, v]) => ['ucs2.' + k, v])]) {
  print(k, f.name, f.length, 'prototype' in f, Reflect.ownKeys(f).join());
}
const samples = ['ليهمابتكلموشعربي؟', '他们为什么不说中文',
  'Pročprostěnemluvíčesky', 'bücher', 'ü', '😀', 'abc', '', 'a-b-c', 'é-x', '-', '\ud800', 'mañana', 'MAÑANA', 'あいう'];
for (const s of samples) {
  const e = punycode.encode(s);
  let d; try { d = punycode.decode(e); } catch (err) { d = err.message; }
  print('encode', show(s), show(e), show(d), show(punycode.ucs2.decode(s)));
}
for (const s of ['abc-', 'bcher-kva', 'ihqwcrb4cv8a8dqg056pqjye', '9', 'a-9', 'é', 'zzzzzzzzzzzzz', '99999999', 'aa-ü', 'ü-', '-a']) {
  try { print('decode', show(s), show(punycode.decode(s))); } catch (e) { print('decode', show(s), e.name, e.message); }
}
for (const d of ['mañana.com', 'xn--maana-pta.com', 'bücher.de', 'user@bücher.de', 'a@b@ü.de', 'ü。ö．ä｡c', '☃-⌘.com', 'xn--n3h.com', 'XN--MAANA-PTA.COM', 'xn--zz.xn--9.com', '', '.', 'a..b']) {
  let a, u;
  try { a = punycode.toASCII(d); } catch (e) { a = e.message; }
  try { u = punycode.toUnicode(d); } catch (e) { u = e.message; }
  print('domain', show(d), show(a), show(u));
}
try { punycode.toUnicode('xn--ü.xn--99999999'); } catch (e) { print('last label wins', e.message); }
print(show(punycode.ucs2.encode([0x61, 0x1f600, 0xd800])), show(punycode.ucs2.decode('😀\ud800x')));
try { punycode.ucs2.encode([0x110000]); } catch (e) { print(e.name, e.message); }
for (const [name, f] of [['toASCII', punycode.toASCII], ['toUnicode', punycode.toUnicode], ['encode', punycode.encode], ['decode', punycode.decode], ['ucs2.decode', punycode.ucs2.decode]]) {
  for (const v of [null, undefined, 5, ['a'], [], new String('mañana'), { length: 0 }]) {
    try { print(name, show(v), show(f(v))); } catch (e) { print(name, show(v), e.name, e.message); }
  }
}
