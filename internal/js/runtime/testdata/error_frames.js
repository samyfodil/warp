// The frames of the errors the Error constructors make, as V8 skips them (ErrorUtils::Construct:
// through new.target's frame when it is a function of its own, else the constructor's own), the
// frames Error.captureStackTrace skips the same way, and the constructor's frame in a trace taken
// while it runs. Each case prints its frames, with their line and column, down to the driver that
// called it.
const out = [];
const frames = (s) => {
  if (s === undefined) return 'undefined';
  const fs = [];
  for (const l of String(s).split('\n').slice(1)) {
    const t = l.trim();
    if (t.startsWith('at driver ')) break;
    fs.push(t.replace(/ \(.*?(:\d+:\d+)?\)$/, (m, pos) => pos ? ' ' + pos.slice(1) : ''));
  }
  return fs.join(' < ');
};
class E extends Error {}
class E1 extends Error { constructor(m) { super(m); } }
class E2 extends E1 { constructor(m) { super(m); this.extra = 1; } }
class EIn extends Error { constructor() { super('in'); this.inner = new Error('inner').stack; } }
class EArrow extends Error { constructor() { const f = () => super('arrow'); f(); } }
function F() { return new Error('f'); }
function G() { return Error('g'); }
function makeE() { return new E('e'); }
function makeE2() { return new E2('e2'); }
function mk() { return new Error('mk'); }
function NT() {}
function plain() { return new Error('x').stack; }
function call() { return Error('x').stack; }
function viaF() { return F().stack; }
function viaG() { return G().stack; }
function subclass() { return new E('x').stack; }
function subclassCtor() { return new E1('x').stack; }
function subclass2() { return new E2('x').stack; }
function viaMakeE() { return makeE().stack; }
function viaMakeE2() { return makeE2().stack; }
function inner() { return new EIn().inner; }
function superInArrow() { return new EArrow().stack; }
function reflectNT() { return Reflect.construct(Error, ['x'], E).stack; }
function reflectNTfn() { return Reflect.construct(Error, ['x'], NT).stack; }
function reflectE1() { return Reflect.construct(E1, ['x']).stack; }
function ntBound() { return Reflect.construct(Error, ['x'], NT.bind(null)).stack; }
function ntProxy() { return Reflect.construct(Error, ['x'], new Proxy(NT, {})).stack; }
function ntSelf() { return Reflect.construct(Error, ['x'], ntSelf).stack; }
function typeErr() { return new TypeError('t').stack; }
function typeErrSub() { class T extends TypeError {} return new T('t').stack; }
function aggregate() { return new AggregateError([], 'a').stack; }
function aggSub() { class A extends AggregateError {} return new A([]).stack; }
function inMap() { return [0].map(Error)[0].stack; }
function inMapNew() { return [0].map(mk)[0].stack; }
function viaCall() { return Error.call(null, 'c').stack; }
function viaApply() { return Reflect.apply(Error, null, ['c']).stack; }
function toStringMsg() { let s; new Error({ toString() { s = new Error('ts').stack; return 'm'; } }); return s; }
function toStringMsgE1() { let s; new E1({ toString() { s = new Error('ts').stack; return 'm'; } }); return s; }
function causeGetter() { let s; new Error('m', { get cause() { s = new Error('c').stack; return 1; } }); return s; }
function typeErrMsg() { let s; new TypeError({ toString() { s = new Error('t').stack; return 'm'; } }); return s; }
function typeErrCall() { let s; TypeError({ toString() { s = new Error('t').stack; return 'm'; } }); return s; }
function aggIter() { let s; new AggregateError({ *[Symbol.iterator]() { s = new Error('it').stack; } }, 'm'); return s; }
function aggMsg() { let s; new AggregateError([], { toString() { s = new Error('ms').stack; return 'm'; } }); return s; }
function limitInToString() {
  const saved = Error.stackTraceLimit;
  const e = new Error({ toString() { Error.stackTraceLimit = 1; return 'm'; } });
  Error.stackTraceLimit = saved;
  return e.stack;
}
function limitZeroInToString() {
  const saved = Error.stackTraceLimit;
  const e = new Error({ toString() { Error.stackTraceLimit = 0; return 'm'; } });
  Error.stackTraceLimit = saved;
  return e.stack;
}
function captureFn() { const o = {}; (function cap() { Error.captureStackTrace(o, cap); })(); return o.stack; }
function captureNone() { const o = {}; Error.captureStackTrace(o); return o.stack; }
function captureCtor() { function K() { Error.captureStackTrace(this, K); } return new K().stack; }
function capBound() { const o = {}; Error.captureStackTrace(o, capBound.bind(null)); return o.stack; }
function capProxy() { const o = {}; Error.captureStackTrace(o, new Proxy(capProxy, {})); return o.stack; }
function capBuiltin() { const o = {}; Error.captureStackTrace(o, Array.prototype.map); return o.stack; }
function capObj() { const o = {}; Error.captureStackTrace(o, {}); return o.stack; }
function capArrow() { const a = () => { const o = {}; Error.captureStackTrace(o, a); return o.stack; }; return a(); }
function capInMap() { return [0].map(function cb() { const o = {}; Error.captureStackTrace(o); return o.stack; })[0]; }
function capInMapSkip() { return [0].map(function cb() { const o = {}; Error.captureStackTrace(o, cb); return o.stack; })[0]; }
function throwNew() { try { throw new Error('thrown'); } catch (e) { return e.stack; } }
function throwSub() { try { throw new E2('thrown'); } catch (e) { return e.stack; } }
// What a builtin constructor throws: V8 shows the constructor's frame, save Proxy's.
function proxyBadTarget() { try { new Proxy('x', {}); } catch (e) { return e.stack; } }
function proxyBadHandler() { try { new Proxy({}, 1); } catch (e) { return e.stack; } }
function proxyRevocableBad() { try { Proxy.revocable('x', {}); } catch (e) { return e.stack; } }
function mapNotIterable() { try { new Map(1); } catch (e) { return e.stack; } }
function weakRefBad() { try { new WeakRef(1); } catch (e) { return e.stack; } }
function callerViaError() { let c; new Error({ toString: function ts() { c = ts.caller; return 'm'; } }); return 'at ' + (c && c.name); }
function callerViaTypeError() { let c; TypeError({ toString: function ts() { c = ts.caller; return 'm'; } }); return 'at ' + (c && c.name); }
function callerViaAggregate() { let c; new AggregateError([], { toString: function ts() { c = ts.caller; return 'm'; } }); return 'at ' + String(c && c.name); }
function driver(f) { return f(); }
const cases = [plain, call, viaF, viaG, subclass, subclassCtor, subclass2, viaMakeE, viaMakeE2, inner, superInArrow,
  reflectNT, reflectNTfn, reflectE1, ntBound, ntProxy, ntSelf, typeErr, typeErrSub, aggregate, aggSub, inMap, inMapNew,
  viaCall, viaApply, toStringMsg, toStringMsgE1, causeGetter, typeErrMsg, typeErrCall, aggIter, aggMsg, limitInToString,
  limitZeroInToString, captureFn, captureNone, captureCtor, capBound, capProxy, capBuiltin, capObj, capArrow, capInMap,
  capInMapSkip, throwNew, throwSub, proxyBadTarget, proxyBadHandler, proxyRevocableBad, mapNotIterable, weakRefBad];
for (let round = 0; round < 3; round++) {
  for (const f of cases) {
    let s;
    try { s = driver(f); } catch (e) { s = 'THROW\n' + e.message; }
    out.push(f.name + ': ' + frames(s));
  }
}
for (const f of [callerViaError, callerViaTypeError, callerViaAggregate]) out.push(f.name + ': ' + driver(f));
if (typeof process === 'object') console.log(out.join('\n'));
