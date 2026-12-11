// f.caller from every kind of call site, against node's (fn_caller_node.txt): across new, super(),
// Reflect.construct, bound functions, eval, getters, coercions, proxy traps and JSON's callbacks,
// which V8 looks through, and builtins V8 runs as strict JS functions, which hide the caller.
var out = [];
const nm = (f) => f === null ? 'null' : f === undefined ? 'undef' : (f.name || 'anon');

function f() { return nm(f.caller); }
function F() { this.c = nm(F.caller); }
class C { constructor() { this.c = nm(F2.caller); } }
function F2() { return new C().c; }
function Base() { this.c = nm(Base.caller); }
class Sub extends Base {}
const calls = [
  function viaNew() { return new F().c; },
  function viaNewIndirect() { return F2(); },
  function viaSuper() { return new Sub().c; },
  function viaReflectConstruct() { return Reflect.construct(F, []).c; },
  function viaMap() { return [1].map(function cb() { return nm(cb.caller); })[0]; },
  function viaMapF() { return [1].map(f)[0]; },
  function viaGetter() { const o = { get x() { return f(); } }; return o.x; },
  function viaToString() { const o = { toString: f }; return `${o}`; },
  function viaProxy() { const p = new Proxy({}, { get: f }); return p.x; },
  function viaJSON() { return JSON.parse(JSON.stringify({ toJSON: f })); },
  function viaSort() { let r; [2, 1].sort(function cmp(a, b) { r = nm(cmp.caller); return a - b; }); return r; },
  function viaEvalTop() { return eval('f()'); },
  function viaEvalFn() { return eval('(function inEval() { return f(); })()'); },
  function viaNewFunction() { return new Function('f', 'return f()')(f); },
  function viaArrow() { return (() => f())(); },
  function viaApplyArgs() { return f.apply(null, arguments); },
  function viaBound() { return f.bind(null)(); },
  function viaBoundNew() { const B = F.bind(null); return new B().c; },
  function viaGen() { function* g() { yield f(); } return g().next().value; },
  function strictCaller() { 'use strict'; return f(); },
  function viaStrictArrow() { 'use strict'; return (() => f())(); },
  function viaTagged() { return ((s) => f())`x`; },
  function viaRecursion() { const r = (n) => n ? r(n - 1) : f(); return r(2); },
  function viaCallback() { const call = (cb) => cb(); return call(f); },
];
for (let round = 0; round < 3; round++) {
  for (const run of calls) {
    let r;
    try { r = run(); } catch (e) { r = 'THROW ' + e.message; }
    if (round === 0) out.push(run.name + ': ' + r);
    else if (out[calls.indexOf(run)] !== run.name + ': ' + r) out.push('round ' + round + ' ' + run.name + ': ' + r);
  }
}

let seen;
function g() { seen = nm(g.caller); return 1; }
function k(a, b) { seen = nm(k.caller); return 0; }
const iter = { [Symbol.iterator]() { return [1][Symbol.iterator](); } };
const ta = new Uint8Array([2, 1]);
const builtins = {
  forEach() { [1].forEach(g); }, map() { [1].map(g); }, filter() { [1].filter(g); }, some() { [1].some(g); },
  every() { [1].every(g); }, find() { [1].find(g); }, findIndex() { [1].findIndex(g); }, findLast() { [1].findLast(g); },
  reduce() { [1, 2].reduce(g); }, reduceRight() { [1, 2].reduceRight(g); }, flatMap() { [1].flatMap(g); },
  sort() { [2, 1].sort(k); }, toSorted() { [2, 1].toSorted(k); }, from() { Array.from([1], g); },
  fromIter() { Array.from(iter, g); }, taMap() { ta.map(g); }, taSort() { ta.slice().sort(k); },
  mapForEach() { new Map([[1, 1]]).forEach(g); }, setForEach() { new Set([1]).forEach(g); },
  replace() { 'a'.replace('a', g); }, replaceRe() { 'a'.replace(/a/, g); }, replaceAll() { 'a'.replaceAll('a', g); },
  jsonParse() { JSON.parse('[1]', g); }, jsonReplacer() { JSON.stringify([1], g); }, toJSON() { JSON.stringify({ toJSON: g }); },
  promiseCtor() { new Promise(g); }, groupBy() { Object.groupBy([1], g); },
  call() { g.call(null); }, apply() { g.apply(null, []); }, reflectApply() { Reflect.apply(g, null, []); },
  stringCtor() { String({ toString: g }); }, join() { [{ toString: g }].join(); }, numberCtor() { Number({ valueOf: g }); },
  plus() { +{ valueOf: g }; }, templ() { `${{ toString: g }}`; }, instanceOf() { ({}) instanceof { [Symbol.hasInstance]: g }; },
  proxyGet() { new Proxy({}, { get: g }).x; }, proxyHas() { 'x' in new Proxy({}, { has: g }); },
  defineGetter() { const o = {}; o.__defineGetter__('x', g); o.x; }, matchAll() { [...'a'.matchAll({ [Symbol.matchAll]: g })]; },
  definePropertyDesc() { Object.defineProperty({}, 'x', Object.defineProperty({}, 'value', { get: g })); },
  dateCtor() { new Date({ valueOf: g }); }, fill() { [0].fill(0, { valueOf: g }); },
  localeCompare() { 'a'.localeCompare({ toString: g }); }, errorCtor() { new Error({ toString: g }); },
  ownKeysTrap() { Reflect.ownKeys(new Proxy({}, { ownKeys: g })); }, keysTrap() { Object.keys(new Proxy({}, { ownKeys: g })); },
};
for (const [name, run] of Object.entries(builtins)) {
  seen = '-';
  try { run(); } catch (e) { if (seen === '-') seen = 'THROW ' + e.message; }
  out.push(name + ': ' + seen);
}

Promise.resolve().then(f).then((r) => {
  out.push('then: ' + r);
  if (typeof process === 'object') console.log(out.join('\n'));
});
