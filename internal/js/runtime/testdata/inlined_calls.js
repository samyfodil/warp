// A call the compiler inlined is a frame like any other, against node 26: the CallSite API gives its
// function, receiver and names, captureStackTrace skips through it, and a function it calls or a getter
// it runs finds it as its caller and reads its arguments. Each call runs in a loop, where the compiler
// inlines.
var out = [];
function sites() {
  const saved = Error.prepareStackTrace;
  Error.prepareStackTrace = (e, cs) => cs;
  const cs = new Error().stack;
  Error.prepareStackTrace = saved;
  return cs;
}
const site = (cs, i, fn, recv) => [cs[i].getFunction() === fn, cs[i].getThis() === recv, cs[i].getFunctionName(),
  cs[i].isToplevel()].join(',');
const msite = (cs, i, fn, recv) => [cs[i].getFunction() === fn, cs[i].getThis() === recv, cs[i].getFunctionName(),
  cs[i].getTypeName(), cs[i].getMethodName()].join(',');
const frame = (s, i) => (s.split('\n')[i] || 'none').trim().replace(/ \(.*\)$/, '');

function inl(a) { a = 1; return sites(); }
const plainInl = function (a) { return sites(); }; // not a property of the global object, here or in a module
const go = { get cs() { return sites(); } };
function viaGetter(a, o) { a = 2; return o.cs; }
const mo = { m(a) { return sites(); } };
function Pt() { this.k = 1; }
Pt.prototype.where = function (a) { return sites(); };
const pt = new Pt();
function trace(a) { return new Error('t').stack; }
function traceM(a) { return trace(a); }
const tm = { traceM };
function who() { return who.caller; }
function viaCall(a) { return who(); }
const wo = {};
Object.defineProperty(wo, 'who', { get: function gw() { return gw.caller; } });
function viaGet(a, o) { return o.who; }
function strictInl(a) { 'use strict'; return who(); }
function argsInl(a) { a = 3; return argsPeek(); }
function argsPeek() { const A = argsInl.arguments; return A === null ? 'null' : A.length + ':' + Array.prototype.join.call(A, ','); }
function capInl(a) { const o = {}; Error.captureStackTrace(o, capInl); return o.stack; }
function sloppyIn(a) { return sites(); }
function strictOuter() { 'use strict'; let cs; for (let i = 0; i < 3; i++) cs = sloppyIn(i); return cs; }
function strictIn(a) { 'use strict'; return sites(); }
function sloppyOuter() { let cs; for (let i = 0; i < 3; i++) cs = strictIn(i); return cs; }
const kinds = (cs) => cs.slice(1, 4).map((c) => c.getFunctionName() + ':' + typeof c.getFunction() + ':' + typeof c.getThis()).join(' ');

function run() {
  let cs, s, c, r;
  for (let i = 0; i < 3; i++) cs = inl(i);
  out.push('call ' + site(cs, 1, inl, globalThis));
  const names = (cs) => cs[1].getTypeName() + '|' + cs[1].getMethodName() + '|' + String(cs[1]).replace(/ \(.*\)$/, '');
  for (let i = 0; i < 3; i++) cs = plainInl(i);
  out.push('names ' + names(cs) + ' once ' + names(plainInl(0)));
  for (let i = 0; i < 3; i++) cs = viaGetter(i, go);
  out.push('getter ' + site(cs, 2, viaGetter, globalThis));
  for (let i = 0; i < 3; i++) cs = mo.m(i);
  out.push('method ' + msite(cs, 1, mo.m, mo));
  for (let i = 0; i < 3; i++) cs = pt.where(i);
  out.push('proto ' + msite(cs, 1, Pt.prototype.where, pt));
  for (let i = 0; i < 3; i++) s = tm.traceM(i);
  out.push('frame ' + frame(s, 2) + ' < ' + frame(s, 3));
  for (let i = 0; i < 3; i++) c = viaCall(i);
  out.push('caller ' + (c === viaCall));
  for (let i = 0; i < 3; i++) c = viaGet(i, wo);
  out.push('callerGetter ' + (c === viaGet));
  for (let i = 0; i < 3; i++) c = strictInl(i);
  out.push('strictCaller ' + c);
  for (let i = 0; i < 3; i++) r = argsInl(i, 'x');
  out.push('arguments ' + r);
  for (let i = 0; i < 3; i++) s = capInl(i);
  out.push('capture ' + frame(s, 1));
  function local(a) { return sites(); }
  for (let i = 0; i < 3; i++) cs = local(i);
  out.push('local ' + typeof cs[1].getFunction() + ',' + cs[1].getFunctionName() + ',' + (cs[1].getThis() === globalThis));
}
run();
for (let i = 0; i < 3; i++) out.push('top ' + (viaCall(i) === viaCall));
out.push('strictOuter ' + kinds(strictOuter()));
out.push('sloppyOuter ' + kinds(sloppyOuter()));

if (typeof process === 'object') console.log(out.join('\n'));
