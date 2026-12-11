// What V8 says, and where its frames point, when an iterator breaks the protocol: a `next` that is
// not callable is named as CallPrinter finds it at the failing step (the spread or the call a
// spread feeds, the operand of a yield*) or by its type and value, a [Symbol.iterator]() that
// returns a primitive and a step that does are reported by V8's fixed messages, and a builtin that
// iterates names the value. Each case prints its message and frames, with their line and column,
// down to the driver that called it.
const out = [];
const frames = (s) => {
  if (s === undefined) return 'undefined';
  const fs = [];
  for (const l of String(s).split('\n').slice(1)) {
    const t = l.trim();
    if (t.startsWith('at driver ') || t.startsWith('at async driver')) break;
    fs.push(t.replace(/ \(.*?(:\d+:\d+)?\)$/, (m, pos) => pos ? ' ' + pos.slice(1) : '').replace(/^at \S+?(:\d+:\d+)$/, 'at <anon>$1'));
  }
  return fs.join(' < ');
};
const show = (e) => e.constructor.name + ': ' + e.message + ' | ' + frames(e.stack);
const withNext = (next) => ({ [Symbol.iterator]() { return { next }; } });
const withRes = (r) => ({ [Symbol.iterator]() { return { next() { return r; } }; } });
const withIter = (r) => ({ [Symbol.iterator]() { return r; } });
const withReturn = (r) => ({ [Symbol.iterator]() { return { next() { return { value: 1, done: false }; }, return() { return r; } }; } });
const aWithNext = (next) => ({ [Symbol.asyncIterator]() { return { next }; } });
const aWithIter = (r) => ({ [Symbol.asyncIterator]() { return r; } });
const aWithRes = (r) => ({ [Symbol.asyncIterator]() { return { next() { return r; } }; } });
const x = withNext(1);
const mk = () => withNext(1);
const box = { x, mk };
function F() {}
class B { constructor() {} }
const o = { m() {} };
function driver(f) { return f(); }
function forOf() { for (const v of x) {} }
function forOfCall() { for (const v of mk()) {} }
function forOfLet() { let v; for (v of x) {} }
function spreadId() { return [...x]; }
function spreadMember() { return [...box.x]; }
function spreadCall() { return [...mk()]; }
function spreadMethod() { return [...box.mk()]; }
function spreadMid() { return [1, ...x, 2]; }
function spreadNested() { return [[...x]]; }
function callSpread() { return Math.max(...x); }
function callSpreadFirst() { return Math.max(...x, 1); }
function callSpreadTwo() { return Math.max(...[1], ...x); }
function methodSpread() { return o.m(...x); }
function localSpread() { const f = (...a) => a; return f(...x); }
function newSpread() { return new F(...x); }
function newSpreadMember() { const q = { F }; return new q.F(...x); }
function superSpread() { class C extends B { constructor() { super(...x); } } return new C(); }
function destr() { const [a] = x; }
function destrAssign() { let a; [a] = x; }
function destrParam() { (([a]) => a)(x); }
function destrNested() { const [{ a }] = x; }
function destrForOf() { for (const [a] of [x]) {} }
function ysId() { function* g() { yield* x; } g().next(); }
function ysParen() { function* g() { yield* (x); } g().next(); }
function ysCall() { function* g() { yield* mk(); } g().next(); }
function ysMember() { function* g() { yield* box.x; } g().next(); }
function ysMethod() { function* g() { yield* box.mk(); } g().next(); }
function nextUndef() { for (const v of withNext(undefined)) {} }
function nextStr() { for (const v of withNext('abc')) {} }
function nextNull() { for (const v of withNext(null)) {} }
function nextObj() { for (const v of withNext({})) {} }
function nextSym() { for (const v of withNext(Symbol('q'))) {} }
function nextBig() { for (const v of withNext(2n)) {} }
function nextTrue() { for (const v of withNext(true)) {} }
function nextArr() { for (const v of withNext([1])) {} }
function arrayFrom() { return Array.from(x); }
function mapCtor() { return new Map(x); }
function weakSetCtor() { return new WeakSet(x); }
function typedFrom() { return Uint8Array.from(x); }
function fromEntries() { return Object.fromEntries(x); }
function iterFromNext() { return Iterator.from({ next: 1 }).next(); }
function iterForOf() { for (const v of withIter(1)) {} }
function iterUndef() { for (const v of withIter(undefined)) {} }
function iterSpread() { return [...withIter('s')]; }
function iterCallSpread() { return Math.max(...withIter(1)); }
function iterDestr() { const [a] = withIter(1); }
function iterYieldStar() { function* g() { yield* withIter(1); } g().next(); }
function iterArrayFrom() { return Array.from(withIter(1)); }
function iterMapCtor() { return new Map(withIter(1)); }
function iterFrom() { return Iterator.from(withIter(1)); }
function iterFromClass() { class Q { [Symbol.iterator]() { return 1; } } return Iterator.from(new Q()); }
function resForOf() { for (const v of withRes(1)) {} }
function resSpread() { return [...withRes(1)]; }
function resCallSpread() { return Math.max(...withRes(1)); }
function resDestr() { const [a] = withRes(1); }
function resYieldStar() { function* g() { yield* withRes(1); } g().next(); }
function resArrayFrom() { return Array.from(withRes(1)); }
function resSetCtor() { return new Set(withRes(1)); }
function resUndef() { for (const v of withRes(undefined)) {} }
function resNull() { for (const v of withRes(null)) {} }
function resStr() { for (const v of withRes('abc')) {} }
function resSym() { for (const v of withRes(Symbol('q'))) {} }
function resBig() { for (const v of withRes(10n)) {} }
function resNeg0() { for (const v of withRes(-0)) {} }
function resFloat() { for (const v of withRes(1.5)) {} }
function retBreak() { for (const v of withReturn(1)) break; }
function retDestr() { const [a] = withReturn(1); }
function retThrow() { for (const v of withReturn(1)) throw new Error('inner'); }
const cases = [forOf, forOfCall, forOfLet, spreadId, spreadMember, spreadCall, spreadMethod, spreadMid, spreadNested,
  callSpread, callSpreadFirst, callSpreadTwo, methodSpread, localSpread, newSpread, newSpreadMember, superSpread, destr,
  destrAssign, destrParam, destrNested, destrForOf, ysId, ysParen, ysCall, ysMember, ysMethod, nextUndef, nextStr,
  nextNull, nextObj, nextSym, nextBig, nextTrue, nextArr, arrayFrom, mapCtor, weakSetCtor, typedFrom, fromEntries,
  iterFromNext, iterForOf, iterUndef, iterSpread, iterCallSpread, iterDestr, iterYieldStar, iterArrayFrom, iterMapCtor,
  iterFrom, iterFromClass, resForOf, resSpread, resCallSpread, resDestr, resYieldStar, resArrayFrom, resSetCtor,
  resUndef, resNull, resStr, resSym, resBig, resNeg0, resFloat, retBreak, retDestr, retThrow];
async function forAwaitNext() { for await (const v of aWithNext(1)) {} }
async function forAwaitIter() { for await (const v of aWithIter(1)) {} }
async function forAwaitRes() { for await (const v of aWithRes(1)) {} }
async function forAwaitSyncNext() { for await (const v of x) {} }
async function forAwaitSyncIter() { for await (const v of withIter(1)) {} }
async function forAwaitSyncRes() { for await (const v of withRes(1)) {} }
async function asyncYsNext() { async function* g() { yield* aWithNext(1); } await g().next(); }
async function asyncYsIter() { async function* g() { yield* aWithIter(1); } await g().next(); }
async function asyncYsRes() { async function* g() { yield* aWithRes(1); } await g().next(); }
async function asyncYsSync() { async function* g() { yield* x; } await g().next(); }
async function promiseAll() { await Promise.all(x); }
async function promiseAllIter() { await Promise.all(withIter(1)); }
async function promiseAllRes() { await Promise.all(withRes(1)); }
async function fromAsyncNext() { await Array.fromAsync(aWithNext(1)); }
async function fromAsyncIter() { await Array.fromAsync(aWithIter(1)); }
async function fromAsyncRes() { await Array.fromAsync(aWithRes(1)); }
async function fromAsyncSyncRes() { await Array.fromAsync(withRes(1)); }
const asyncCases = [forAwaitNext, forAwaitIter, forAwaitRes, forAwaitSyncNext, forAwaitSyncIter, forAwaitSyncRes,
  asyncYsNext, asyncYsIter, asyncYsRes, asyncYsSync, promiseAll, promiseAllIter, promiseAllRes, fromAsyncNext,
  fromAsyncIter, fromAsyncRes, fromAsyncSyncRes];
async function main() {
  for (let round = 0; round < 2; round++) {
    for (const f of cases) {
      let s;
      try { driver(f); s = 'ok'; } catch (e) { s = show(e); }
      out.push(f.name + ': ' + s);
    }
    for (const f of asyncCases) {
      let s;
      try { await driver(f); s = 'ok'; } catch (e) { s = show(e); }
      out.push(f.name + ': ' + s);
    }
  }
}
main().then(() => { if (typeof process === 'object') console.log(out.join('\n')); });
