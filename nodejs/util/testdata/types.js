// util.types: the exports' shape, and every predicate over values that have the internal slot it
// asks about, values that only look as if they do (a spoofed Symbol.toStringTag, a prototype, a
// subclass), proxies, values from another realm, and primitives.
const util = require('util');
const vm = require('vm');
const t = util.types;
const keys = Object.keys(t);
print(keys.length, keys.join());
for (const k of keys) print(k, typeof t[k], t[k].name, t[k].length);
print(t === require('util/types'));
function* gen() {}
async function af() {}
async function* agen() {}
class SubMap extends Map {}
class SubErr extends TypeError {}
const other = vm.runInNewContext('({ date: new Date(0), map: new Map(), err: new Error("x"), re: /x/, ab: new ArrayBuffer(1), fn: function* () {}, p: Promise.resolve(), arr: [] })');
const values = {
  date: new Date(0), dateProto: Date.prototype, fakeDate: { [Symbol.toStringTag]: 'Date' },
  regexp: /a/g, regexpProto: RegExp.prototype, map: new Map(), subMap: new SubMap(), mapProto: Map.prototype,
  set: new Set(), weakMap: new WeakMap(), weakSet: new WeakSet(), arrayBuffer: new ArrayBuffer(2),
  sab: new SharedArrayBuffer(2), dataView: new DataView(new ArrayBuffer(2)), u8: new Uint8Array(2),
  promise: Promise.resolve(1), thenable: { then() {} }, proxy: new Proxy({}, {}), proxyFn: new Proxy(function () {}, {}),
  proxyMap: new Proxy(new Map(), {}), mapIter: new Map().entries(), setIter: new Set().values(), arrayIter: [].values(),
  args: (function () { return arguments; })(), error: new Error('e'), typeError: new TypeError('t'), subErr: new SubErr('s'),
  errLike: Object.create(Error.prototype), domException: new DOMException('d'), genObj: gen(), agenObj: agen(),
  gen, af, agen, arrow: () => {}, bound: gen.bind(null), plainFn: function () {}, classFn: class {},
  numObj: new Number(1), strObj: new String('s'), boolObj: new Boolean(false), symObj: Object(Symbol('s')), bigObj: Object(1n),
  num: 1, str: 's', bool: true, sym: Symbol('x'), big: 1n, undef: undefined, nul: null, obj: {}, arr: [],
  otherDate: other.date, otherMap: other.map, otherErr: other.err, otherRe: other.re, otherAb: other.ab, otherGen: other.fn, otherPromise: other.p,
};
for (const [name, v] of Object.entries(values)) {
  print(name, keys.filter((k) => t[k](v)).join() || '-');
}
