// Where a frame making a direct eval points when the eval's source does not compile: V8 checks and
// compiles it in a call of its own before the eval's (ResolvePossiblyDirectEval), at the position the
// code before that call has, which a pending expression position (the read of the callee or of an
// argument) moves, but no read inside a `with`; a throw in the eval's code points at the eval's call.
// Each case prints its message and frames, with their line and column, down to the driver that called
// it. (V8 makes `eval(...args)` an indirect eval, v8:5690, so no case spreads.)
const out = [];
const frames = (s) => {
  if (s === undefined) return 'undefined';
  const fs = [];
  for (const l of String(s).split('\n').slice(1)) {
    const t = l.trim();
    if (t.startsWith('at driver ')) break;
    fs.push(t.replace(/ \(.*?(:\d+:\d+)?\)$/, (m, pos) => pos ? ' ' + pos.slice(1) : '').replace(/^at \S+?(:\d+:\d+)$/, 'at <anon>$1'));
  }
  return fs.join(' < ');
};
const show = (e) => e.constructor.name + ': ' + e.message + ' | ' + frames(e.stack);
function foo() {}
function bad() { return '1 +'; }
function stmt() { try { return   eval('1 +'); } catch (e) { return show(e); } }
function exprStmt() { try {   eval('1 +'); } catch (e) { return show(e); } }
function argCall() { try { return eval(  bad()); } catch (e) { return show(e); } }
function argRead() { try { const s = '1 +'; return eval(  s); } catch (e) { return show(e); } }
function argMember() { try { const o = { s: '1 +' }; return eval(o.  s); } catch (e) { return show(e); } }
function argTemplate() { try { const s = '1'; return eval(`${s} +`); } catch (e) { return show(e); } }
function nested() { try { foo(1,   eval('1 +')); } catch (e) { return show(e); } }
function assigned() { try { let r; r =   eval('1 +'); return r; } catch (e) { return show(e); } }
function withBody() { try { with ({}) { foo(1,   eval('1 +')); } } catch (e) { return show(e); } }
function withNested() { try { with ({}) { return (function () { foo(1,   eval('1 +')); })(); } } catch (e) { return show(e); } }
function strict() { 'use strict'; try { return   eval('1 +'); } catch (e) { return show(e); } }
function arrow() { try { const f = () =>   eval('1 +'); return f(); } catch (e) { return show(e); } }
function inCode() { try { return eval('  throw new Error("x")'); } catch (e) { return show(e); } }
function inCodeCall() { try { return eval('foo(); null.x'); } catch (e) { return show(e); } }
function early() { try { return eval('let a; let a;'); } catch (e) { return show(e); } }
function driver(f) { return f(); }
const cases = [stmt, exprStmt, argCall, argRead, argMember, argTemplate, nested, assigned, withBody, withNested,
  strict, arrow, inCode, inCodeCall, early];
for (let round = 0; round < 2; round++) {
  for (const f of cases) {
    let s;
    try { s = driver(f); } catch (e) { s = 'THROW ' + e.message; }
    out.push(f.name + ': ' + s);
  }
}
if (typeof process === 'object') console.log(out.join('\n'));
