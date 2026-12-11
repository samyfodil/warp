// What V8 (node 26) says when a builtin is handed a receiver or an argument it refuses: a brand check
// (incompatible receiver, called on non-object, called on null or undefined), a value that is not
// callable, not a constructor or not iterable, a detached or out-of-bounds buffer, a species or
// derived constructor that builds the wrong thing, and the messages Promise, the iterator helpers,
// Uint8Array's base64 and hex, Atomics and Intl give. Each case prints its message; a promise
// prints when it settles.
const out = [];
const con = { log: (...a) => out.push(a.map(String).join(' ')) };
out.push('== p7');
(function (console) {
function t(name, f) { try { console.log(name, '->', String(f())); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
const vals = {undef: undefined, null: null, num: 1, str: 's', bool: true, sym: Symbol('q'), big: 1n, obj: {}, arr: [1], fn: function g() {}};
for (const [k, v] of Object.entries(vals)) {
  t('call ' + k, () => Function.prototype.call.call(v));
  t('apply ' + k, () => Reflect.apply(v, null, []));
  t('fpapply ' + k, () => Function.prototype.apply.call(v));
  t('bind ' + k, () => Function.prototype.bind.call(v));
  t('construct ' + k, () => Reflect.construct(v, []));
  t('construct nt ' + k, () => Reflect.construct(function () {}, [], v));
  t('create ' + k, () => Object.create(v));
  t('setProto ' + k, () => Object.setPrototypeOf({}, v));
  t('__proto__ set ' + k, () => { const o = {}; o.__proto__ = v; return Object.getPrototypeOf(o) === v; });
  t('Reflect.setProto ' + k, () => Reflect.setPrototypeOf({}, v));
  t('groupBy cb ' + k, () => Object.groupBy([1], v));
  t('mgroupBy cb ' + k, () => Map.groupBy([1], v));
  t('defineGetter ' + k, () => ({}).__defineGetter__('x', v));
  t('toLocaleString ' + k, () => Object.prototype.toLocaleString.call(v));
  t('ta from this ' + k, () => Uint8Array.from.call(v, []));
  t('captureStackTrace ' + k, () => Error.captureStackTrace(v));
  t('fromEntries ' + k, () => Object.fromEntries(v));
  t('dispose ' + k, () => Iterator.prototype[Symbol.dispose].call(v));
  t('supportedValuesOf ' + k, () => Intl.supportedValuesOf(v));
  t('nf resolved ' + k, () => Intl.NumberFormat.prototype.resolvedOptions.call(v));
  t('dtf resolved ' + k, () => Intl.DateTimeFormat.prototype.resolvedOptions.call(v));
  t('nf format ' + k, () => Object.getOwnPropertyDescriptor(Intl.NumberFormat.prototype, 'format').get.call(v));
  t('re test ' + k, () => RegExp.prototype.test.call(v, 'a'));
  t('re exec ' + k, () => RegExp.prototype.exec.call(v, 'a'));
}
class S extends Uint8Array { static get [Symbol.species]() { return Array; } }
class S2 extends Uint8Array { static get [Symbol.species]() { return function () { return {}; }; } }
const s = new S(4), s2 = new S2(4);
for (const m of ['map', 'filter', 'slice', 'subarray']) {
  t('species Array ' + m, () => s[m](x => x));
  t('species obj ' + m, () => s2[m](x => x));
}
class S3 extends Uint8Array { static get [Symbol.species]() { return function () { return new Uint8Array(1); }; } }
t('species short map', () => new S3(4).map(x => x));
t('species short slice', () => new S3(4).slice());
t('Iterator()', () => Iterator());
t('new Iterator()', () => new Iterator());
})(con);
out.push('== p8');
(function (console) {
function t(name, f) { try { console.log(name, '->', String(f())); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
function detachedTA() { const b = new ArrayBuffer(8); const u = new Uint8Array(b); b.transfer(); return u; }
class D extends Uint8Array { static get [Symbol.species]() { return function () { return detachedTA(); }; } }
for (const m of ['map', 'filter', 'slice', 'subarray']) t('species detached ' + m, () => new D(4)[m](x => x));
function Short() { return new Uint8Array(1); }
function Det() { return detachedTA(); }
function Obj() { return {}; }
for (const [n, C] of [['short', Short], ['det', Det], ['obj', Obj]]) {
  t('from ' + n, () => Uint8Array.from.call(C, [1, 2, 3]));
  t('of ' + n, () => Uint8Array.of.call(C, 1, 2, 3));
}
t('reduce empty', () => [].values().reduce((a, b) => a));
t('gen running', () => { let g; function* f() { g.next(); } g = f(); g.next(); });
t('helper running', () => { let it; it = [1].values().map(() => it.next()); it.next(); });
t('groupBy null', () => Object.groupBy(null, x => x));
t('mgroupBy undef', () => Map.groupBy(undefined, x => x));
})(con);
out.push('== from');
(function (console) {
function t(name, f) { try { const r = f(); if (r instanceof Promise) r.then(v => console.log(name, '=> ok'), e => console.log(name, '=>', e.constructor.name + ': ' + e.message)); else console.log(name, '->', String(r)); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
t('fromAsync null', () => Array.fromAsync(null));
t('fromAsync undef', () => Array.fromAsync());
t('fromAsync mapfn 1', () => Array.fromAsync([], 1));
t('fromAsync mapfn {}', () => Array.fromAsync([], {}));
t('from mapfn 1', () => Array.from([], 1));
t('from mapfn {}', () => Array.from([], {}));
t('from null', () => Array.from(null));
t('ta from mapfn 1', () => Uint8Array.from([], 1));
t('ta from null', () => Uint8Array.from(null));
t('ta from this 1', () => Uint8Array.from.call(1, []));
t('ta of this 1', () => Uint8Array.of.call(1, 1));
t('from this 1', () => Array.from.call(1, [1]).length);
t('concat {}', () => Iterator.concat({}));
t('concat sym', () => Iterator.concat(Symbol()));
t('from undef', () => Iterator.from(undefined));
t('from sym', () => Iterator.from(Symbol('x')));
t('flatMap ret null', () => Iterator.prototype.flatMap.call([1].values(), x => null).next());
t('flatMap ret bad', () => Iterator.prototype.flatMap.call([1].values(), x => ({[Symbol.iterator]: 1})).next());
t('flatMap ret ret1', () => Iterator.prototype.flatMap.call([1].values(), x => ({[Symbol.iterator]() { return 1; }})).next());
})(con);
out.push('== getmethod');
(function (console) {
function t(name, f) { try { const r = f(); if (r instanceof Promise) r.then(v => console.log(name, '=> ok'), e => console.log(name, '=>', e.constructor.name + ': ' + e.message)); else console.log(name, '->', String(r)); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
const bad = {[Symbol.iterator]: 1};
t('Array.from', () => Array.from(bad));
t('Array.from str', () => Array.from({[Symbol.iterator]: 'x'}));
t('Uint8Array.from', () => Uint8Array.from(bad));
t('Iterator.from', () => Iterator.from(bad));
t('Iterator.from class', () => { class Q { get [Symbol.iterator]() { return 2; } } return Iterator.from(new Q); });
t('Array.fromAsync', () => Array.fromAsync(bad));
t('Array.fromAsync async', () => Array.fromAsync({[Symbol.asyncIterator]: 1}));
t('spread', () => [...bad]);
t('new Map', () => new Map(bad));
t('Object.groupBy', () => Object.groupBy(bad, x => x));
t('Promise.all', () => Promise.all(bad));
})(con);
out.push('== iterh');
(function (console) {
function t(name, f) { try { const r = f(); console.log(name, '->', String(r)); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
const I = Iterator.prototype, it = () => ({next() { return {done: true}; }});
t('flatMap 1', () => I.flatMap.call(it(), 1));
t('flatMap undef', () => I.flatMap.call(it()));
t('flatMap ok inner 1', () => I.flatMap.call([1].values(), x => 1).next());
t('flatMap inner str', () => I.flatMap.call([1].values(), x => 'ab').next());
t('map 1', () => I.map.call(it(), 1));
t('map str', () => I.map.call(it(), 'x'));
t('map obj', () => I.map.call(it(), {}));
t('filter sym', () => I.filter.call(it(), Symbol('q')));
t('forEach null', () => I.forEach.call(it(), null));
t('reduce 1', () => I.reduce.call(it(), 1));
t('reduce done', () => I.reduce.call(it(), (a, b) => a));
t('find 1n', () => I.find.call(it(), 1n));
t('take -1', () => I.take.call(it(), -1));
t('take str', () => I.take.call(it(), 'x'));
t('take obj', () => I.take.call(it(), {}));
t('take -0.5', () => I.take.call(it(), -0.5));
t('drop -Inf', () => I.drop.call(it(), -Infinity));
t('drop undef', () => I.drop.call(it()));
t('setter 1', () => Object.getOwnPropertyDescriptor(I, Symbol.toStringTag).set.call(1, 'x'));
t('setter proto', () => Object.getOwnPropertyDescriptor(I, Symbol.toStringTag).set.call(I, 'x'));
t('ctor setter 1', () => Object.getOwnPropertyDescriptor(I, 'constructor').set.call(1, 'x'));
t('from iter 1', () => Iterator.from({[Symbol.iterator]: 1}));
t('from iter ret 1', () => Iterator.from({[Symbol.iterator]() { return 1; }}));
t('from str', () => Iterator.from('ab').next().value);
t('from next 1', () => Iterator.from({next: 1}).next());
t('concat 1', () => Iterator.concat(1));
t('concat iter 1', () => Iterator.concat({[Symbol.iterator]: 1}));
t('concat str', () => Iterator.concat('ab'));
t('concat next', () => Iterator.concat({[Symbol.iterator]() { return 1; }}).next());
t('new Iterator', () => new Iterator());
t('Iterator()', () => Iterator());
t('helper next twice', () => { const h = I.map.call({next() { h.next(); return {done: true}; }}, x => x); return h.next(); });
t('gen running', () => { function* g() { it2.next(); yield 1; } const it2 = g(); return it2.next(); });
})(con);
out.push('== species');
(function (console) {
function t(name, f) { try { const r = f(); console.log(name, '->', String(r)); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
const S = (o, c) => { o.constructor = c; return o; };
t('arr ctor 1', () => S([1], 1).map(x => x));
t('arr species 1', () => S([1], {[Symbol.species]: 1}).map(x => x));
t('arr species {}', () => S([1], {[Symbol.species]: {}}).map(x => x));
t('ta ctor 1', () => S(new Uint8Array(1), 1).map(x => x));
t('ta species 1', () => S(new Uint8Array(1), {[Symbol.species]: 1}).map(x => x));
t('ta species Array', () => S(new Uint8Array(1), {[Symbol.species]: Array}).map(x => x));
t('ab ctor 1', () => S(new ArrayBuffer(1), 1).slice());
t('ab species 1', () => S(new ArrayBuffer(1), {[Symbol.species]: 1}).slice());
t('re ctor 1', () => 'a'.split(S(/a/, 1)));
t('re species 1', () => 'a'.split(S(/a/, {[Symbol.species]: 1})));
t('re matchAll species 1', () => 'a'.matchAll(S(/a/g, {[Symbol.species]: 1})));
t('prom ctor 1', () => S(Promise.resolve(), 1).then());
t('prom species 1', () => S(Promise.resolve(), {[Symbol.species]: 1}).then());
t('prom finally ctor 1', () => S(Promise.resolve(), 1).finally());
})(con);
out.push('== u8');
(function (console) {
function t(name, f) { try { const r = f(); console.log(name, '->', typeof r === 'object' ? JSON.stringify(r) : String(r)); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
const U = Uint8Array, det = () => { const b = new ArrayBuffer(4); const u = new U(b); b.transfer(); return u; };
const oob = () => { const b = new ArrayBuffer(8, {maxByteLength: 8}); const u = new U(b, 4, 4); b.resize(2); return u; };
for (const m of ['toBase64', 'toHex']) {
  t(m + ' i8', () => U.prototype[m].call(new Int8Array(2)));
  t(m + ' det', () => det()[m]());
  t(m + ' oob', () => oob()[m]());
  t(m + ' opts 1', () => new U(2)[m](1));
  t(m + ' alphabet', () => new U(2)[m]({alphabet: 'x'}));
  t(m + ' alphabet 1', () => new U(2)[m]({alphabet: 1}));
  t(m + ' omit', () => new U(2)[m]({omitPadding: 1}));
}
for (const m of ['setFromBase64', 'setFromHex']) {
  t(m + ' 1', () => U.prototype[m].call(1, 'aa'));
  t(m + ' i8', () => U.prototype[m].call(new Int8Array(2), 'aa'));
  t(m + ' det', () => det()[m]('aa'));
  t(m + ' oob', () => oob()[m]('aa'));
  t(m + ' num', () => new U(2)[m](1));
  t(m + ' none', () => new U(2)[m]());
  t(m + ' bad', () => new U(2)[m]('!!'));
  t(m + ' odd', () => new U(2)[m]('a'));
  t(m + ' opts', () => new U(2)[m]('aa', 1));
  t(m + ' lastChunk', () => new U(2)[m]('aa', {lastChunkHandling: 'x'}));
}
for (const m of ['fromBase64', 'fromHex']) {
  t(m + ' 1', () => U[m](1));
  t(m + ' none', () => U[m]());
  t(m + ' bad', () => U[m]('!!'));
  t(m + ' odd', () => U[m]('a'));
  t(m + ' strict', () => U[m]('aa', {lastChunkHandling: 'strict'}));
  t(m + ' opts', () => U[m]('aa', 1));
  t(m + ' alpha', () => U[m]('aa', {alphabet: 'z'}));
}
t('escape 1', () => RegExp.escape(1));
t('escape none', () => RegExp.escape());
t('pause 1.5', () => Atomics.pause(1.5));
t('pause s', () => Atomics.pause('1'));
t('pause inf', () => Atomics.pause(Infinity));
t('call 1', () => Function.prototype.call.call(1));
t('apply {}', () => Function.prototype.apply.call({}));
t('bind 1', () => Function.prototype.bind.call(1));
t('toString 1', () => Function.prototype.toString.call(1));
t('it every', () => Iterator.prototype.every.call({}, 'x'));
t('it every next', () => Iterator.prototype.every.call({next: 1}, 'x'));
t('it every nf', () => Iterator.prototype.every.call({next() { return {done: true}; }}, 'x'));
t('it map 1', () => Iterator.prototype.map.call(1, () => 0));
t('it take', () => Iterator.prototype.take.call({next() {}}, -1));
t('it take nan', () => Iterator.prototype.take.call({next() {}}, NaN));
t('it drop', () => Iterator.prototype.drop.call({next() {}}, 'x'));
t('it reduce', () => Iterator.prototype.reduce.call({next() { return {done: true}; }}, () => 0));
t('it from 1', () => Iterator.from(1));
t('it concat', () => Iterator.concat(1));
t('it dispose', () => Iterator.prototype[Symbol.dispose].call(undefined));
})(con);
out.push('== b64');
(function (console) {
function t(name, f) { try { const r = f(); console.log(name, '->', JSON.stringify(r)); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
const cases = ['a', 'ab', 'abc', 'abcd', 'ab=', 'ab==', 'abc=', 'ab=c', 'a===', '====', '=', 'ab==c', 'abcd=', 'abcd==', 'ab!d', 'AB==', 'AQ==', 'AR==', 'ARR=', 'ARE=', 'AQ', 'AR', 'ab cd', 'ab\tcd', ' ab ', 'ab = =', 'ab=\n=', 'abc==', 'ab===', '-_', '+/', 'abÿcd'];
for (const lc of ['loose', 'strict', 'stop-before-partial'])
  for (const c of cases) {
    t(lc + ' ' + JSON.stringify(c), () => Array.from(Uint8Array.fromBase64(c, {lastChunkHandling: lc})));
    t(lc + ' set ' + JSON.stringify(c), () => { const u = new Uint8Array(1); const r = u.setFromBase64(c, {lastChunkHandling: lc}); return [r, Array.from(u)]; });
  }
t('url +', () => Uint8Array.fromBase64('+/', {alphabet: 'base64url'}));
t('url -', () => Array.from(Uint8Array.fromBase64('-_', {alphabet: 'base64url'})));
for (const c of ['a', 'zz', 'a!', '0g', 'ÿÿ', '00 ']) { t('hex ' + JSON.stringify(c), () => Uint8Array.fromHex(c)); t('sethex ' + JSON.stringify(c), () => { const u = new Uint8Array(4); const r = u.setFromHex(c); return [r, Array.from(u)]; }); }
})(con);
out.push('== opt');
(function (console) {
function t(name, f) { try { const r = f(); console.log(name, '->', JSON.stringify(r)); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
const u = new Uint8Array(2);
for (const v of [1, 'x', null, true, Symbol('s'), {}, [], 1n, () => 0, new String('base64')]) {
  t('alpha ' + String(typeof v === 'symbol' ? 'sym' : typeof v === 'function' ? 'fn' : v), () => u.toBase64({alphabet: v}));
  t('lch ' + String(typeof v === 'symbol' ? 'sym' : typeof v === 'function' ? 'fn' : v), () => Uint8Array.fromBase64('', {lastChunkHandling: v}));
}
for (const v of [1, 'x', null, true, Symbol('s'), 1n]) t('opts ' + String(typeof v === 'symbol' ? 'sym' : v), () => u.toBase64(v));
t('opts fn', () => u.toBase64(() => 0));
})(con);
out.push('== kraise');
(function (console) {
const out = [];
const t = (name, f) => {
  try { f(); out.push(name + ' -> ok'); } catch (e) { out.push(name + ' -> ' + e.constructor.name + ': ' + e.message); }
};
const det = (C, n) => { const b = new ArrayBuffer(n); const v = new C(b); b.transfer(); return v; };
const oobTA = () => { const b = new ArrayBuffer(8, { maxByteLength: 16 }); const v = new Int32Array(b, 4, 1); b.resize(2); return v; };
const oobDV = () => { const b = new ArrayBuffer(8, { maxByteLength: 16 }); const v = new DataView(b, 4, 4); b.resize(2); return v; };
for (const [n, a] of [['f64', new Float64Array(1)], ['u8c', new Uint8ClampedArray(1)], ['obj', {}], ['num', 1], ['str', 'ab'], ['arr', [1]]]) {
  t('Atomics.add ' + n, () => Atomics.add(a, 0, 1));
  t('Atomics.load ' + n, () => Atomics.load(a, 0));
  t('Atomics.notify ' + n, () => Atomics.notify(a, 0, 1));
  t('Atomics.wait ' + n, () => Atomics.wait(a, 0, 0, 0));
}
t('Atomics.notify i16', () => Atomics.notify(new Int16Array(4), 0, 1));
t('Atomics.add detached', () => Atomics.add(det(Int32Array, 8), 0, 1));
t('Atomics.load detached', () => Atomics.load(det(Int32Array, 8), 0));
t('Atomics.store detached', () => Atomics.store(det(Int32Array, 8), 0, 1));
t('Atomics.add oob', () => Atomics.add(oobTA(), 0, 1));
t('Atomics.load range', () => Atomics.load(new Int32Array(1), 5));
t('Atomics.pause', () => Atomics.pause(1.5));
t('Atomics.pause str', () => Atomics.pause('x'));
for (const [n, f] of [['toBase64', (v) => v.toBase64()], ['toHex', (v) => v.toHex()], ['setFromBase64', (v) => v.setFromBase64('AA==')], ['setFromHex', (v) => v.setFromHex('00')]]) {
  t('u8 ' + n + ' i8', () => f.call(null, new Int8Array(1)) ?? Uint8Array.prototype[n].call(new Int8Array(1), 'AA=='));
  t('u8 ' + n + ' 1', () => Uint8Array.prototype[n].call(1, '00'));
  t('u8 ' + n + ' detached', () => Uint8Array.prototype[n].call(det(Uint8Array, 4), '00'));
  t('u8 ' + n + ' oob', () => { const b = new ArrayBuffer(8, { maxByteLength: 16 }); const v = new Uint8Array(b, 4, 4); b.resize(2); return Uint8Array.prototype[n].call(v, '00'); });
}
t('dv get oob', () => oobDV().getInt8(0));
t('dv set oob', () => oobDV().setInt8(0, 1));
t('dv byteLength oob', () => oobDV().byteLength);
t('dv byteOffset oob', () => oobDV().byteOffset);
t('dv get range', () => new DataView(new ArrayBuffer(2)).getInt32(0));
t('dv set range', () => new DataView(new ArrayBuffer(2)).setInt32(0, 1));
t('dv get detached', () => det(DataView, 8).getInt32(0));
t('dv set detached', () => det(DataView, 8).setInt32(0, 1));
t('ta detached ctor', () => new Int8Array(det(Int8Array, 8)));
t('ta oob ctor', () => new Int8Array(oobTA()));
t('Error.prototype.toString 1', () => Error.prototype.toString.call(1));
t('Error.prototype.toString str', () => Error.prototype.toString.call('ab'));
t('Map.prototype.get sym', () => Map.prototype.get.call(Symbol('s')));
t('Map.prototype.get map', () => Map.prototype.get.call(new Set()));
t('Set.prototype.has fn', () => Set.prototype.has.call(function foo() {}));
t('Set.prototype.has arr', () => Set.prototype.has.call([1, 2]));
t('WeakMap.prototype.get null', () => WeakMap.prototype.get.call(null));
t('Date getTime null', () => Date.prototype.getTime.call(null));
t('Date toString cls', () => Date.prototype.toString.call(class A {}));
t('Date setTime big', () => Date.prototype.setTime.call(10n));
t('AB byteLength sab', () => Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, 'byteLength').get.call(new SharedArrayBuffer(1)));
t('SAB byteLength ab', () => Object.getOwnPropertyDescriptor(SharedArrayBuffer.prototype, 'byteLength').get.call(new ArrayBuffer(1)));
t('AB slice ta', () => ArrayBuffer.prototype.slice.call(new Uint8Array(1)));
t('DV getInt8 ta', () => DataView.prototype.getInt8.call(new Uint8Array(1)));
t('Symbol toPrimitive 1', () => Symbol.prototype[Symbol.toPrimitive].call(1));
t('Symbol description 1', () => Object.getOwnPropertyDescriptor(Symbol.prototype, 'description').get.call(1));
t('BigInt toString 1', () => BigInt.prototype.toString.call(1));
t('String fromCodePoint', () => String.fromCodePoint(-1));
t('String fromCodePoint 1.5', () => String.fromCodePoint(1.5));
t('String fromCodePoint inf', () => String.fromCodePoint(Infinity));
t('String fromCodePoint big', () => String.fromCodePoint(0x110000));
console.log(out.join('\n'));
})(con);
out.push('== detach');
(function (console) {
const det = () => { const b = new ArrayBuffer(8); const t = new Uint8Array(b); b.transfer(); return t; };
const TA = Object.getPrototypeOf(Uint8Array).prototype;
const out = [];
for (const k of Reflect.ownKeys(TA).sort((a, b) => String(a) < String(b) ? -1 : 1)) {
  const d = Object.getOwnPropertyDescriptor(TA, k);
  const f = d.get || d.value;
  if (typeof f !== 'function' || k === 'constructor') continue;
  try { const r = f.call(det(), () => 1, 0); out.push(String(k) + ' -> ok ' + (typeof r)); } catch (e) { out.push(String(k) + ' -> ' + e.constructor.name + ': ' + e.message); }
}
const dvb = () => { const b = new ArrayBuffer(8); const v = new DataView(b); b.transfer(); return v; };
for (const k of ['getInt8', 'setInt8', 'getFloat64', 'setBigInt64', 'byteLength', 'byteOffset', 'buffer']) {
  try { const v = dvb(); const r = typeof v[k] === 'function' ? v[k](0, 0n) : v[k]; out.push('dv.' + k + ' -> ok'); } catch (e) { out.push('dv.' + k + ' -> ' + e.constructor.name + ': ' + e.message); }
}
const abd = () => { const b = new ArrayBuffer(8, { maxByteLength: 16 }); b.transfer(); return b; };
for (const [k, f] of [['slice', (b) => b.slice(0)], ['resize', (b) => b.resize(1)], ['transfer', (b) => b.transfer()], ['transferToFixedLength', (b) => b.transferToFixedLength()], ['newTA', (b) => new Uint8Array(b)], ['newDV', (b) => new DataView(b)], ['byteLength', (b) => b.byteLength]]) {
  try { f(abd()); out.push('ab.' + k + ' -> ok'); } catch (e) { out.push('ab.' + k + ' -> ' + e.constructor.name + ': ' + e.message); }
}
const oob = () => { const b = new ArrayBuffer(8, { maxByteLength: 16 }); const t = new Uint8Array(b, 4, 4); b.resize(2); return t; };
for (const k of ['at', 'join', 'fill', 'forEach', 'slice', 'subarray', 'set', 'sort', 'values', 'length']) {
  try { const t = oob(); const r = typeof TA[k] === 'function' && k !== 'length' ? t[k](() => 1) : t[k]; out.push('oob.' + k + ' -> ok ' + r); } catch (e) { out.push('oob.' + k + ' -> ' + e.constructor.name + ': ' + e.message); }
}
console.log(out.join('\n'));
})(con);
out.push('== prom');
(function (console) {
function t(name, f) { try { const r = f(); if (r instanceof Promise) r.then(v => console.log(name, '=> ok'), e => console.log(name, '=>', e.constructor.name + ': ' + e.message)); else console.log(name, '->', String(r)); } catch (e) { console.log(name, '->', e.constructor.name + ': ' + e.message); } }
t('ctor no new', () => Promise(() => {}));
t('ctor 1', () => new Promise(1));
t('ctor {}', () => new Promise({}));
t('ctor undef', () => new Promise());
t('exec twice', () => Promise.resolve.call(function (ex) { ex(() => {}, () => {}); ex(() => {}, () => {}); }, 1));
t('exec half', () => Promise.resolve.call(function (ex) { ex(undefined, () => {}); ex(() => {}, () => {}); }, 1));
t('cap 1', () => Promise.resolve.call(function (ex) { ex(1, 2); }, 1));
t('cap res', () => Promise.resolve.call(function (ex) { ex(() => {}, 2); }, 1));
t('cap none', () => Promise.resolve.call(function (ex) {}, 1));
class R extends Promise { static resolve = 1 }
t('all resolve 1', () => Promise.all.call(R, [1]));
t('race resolve 1', () => Promise.race.call(R, [1]));
class O extends Promise { static resolve() { return 1; } }
t('all resolve->1', () => Promise.all.call(O, [1]));
class T extends Promise { static resolve() { return {then: 1}; } }
t('all then 1', () => Promise.all.call(T, [1]));
t('all 1', () => Promise.all(1));
t('all undef', () => Promise.all());
t('allSettled 1', () => Promise.allSettled(1));
t('any 1', () => Promise.any(1));
t('any []', () => Promise.any([]));
t('race 1', () => Promise.race(1));
t('try 1', () => Promise.try(1));
t('then thenable self', () => { let r; const p = new Promise(x => r = x); r(p); return p; });
t('finally {}', () => Promise.prototype.finally.call({}));
t('catch 1', () => Promise.prototype.catch.call(1));
t('species', () => { const p = Promise.resolve(); p.constructor = {[Symbol.species]: 1}; return p.then(); });
t('species2', () => { const p = Promise.resolve(); p.constructor = 1; return p.then(); });
t('withResolvers {}', () => Promise.withResolvers.call({}));
t('await thenable throws', () => (async () => { await {get then() { throw new Error('x'); }}; })());
t('async iter from sync', () => (async () => { for await (const x of [1]) {} })());
})(con);
