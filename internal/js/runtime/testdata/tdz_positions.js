// Where a frame points, and what the message says, when a binding is read or written in its temporal
// dead zone, when `this` is used before super(), and when a derived constructor returns without it: V8
// names the binding and points at the read (or the '=' of a write), and checks a derived constructor's
// explicit return at the closing brace of its body. Each case prints its message and frames, with
// their line and column, down to the driver that called it.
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
const thrower = { toString() { throw new Error('t'); } };
class B {}
function foo() {}
function readRet() { try { return   v; let v = 1; } catch (e) { return show(e); } }
function readAdd() { try { return 1 +   v; let v = 1; } catch (e) { return show(e); } }
function readComma() { try { const r = (0,  v); let v = 1; } catch (e) { return show(e); } }
function readSelf() { try { let x = x + 1; } catch (e) { return show(e); } }
function readDefault() { try { const { a =  b, b } = {}; } catch (e) { return show(e); } }
function readTypeof() { try { typeof   v; let v; } catch (e) { return show(e); } }
function readClosure() { try { g(); let v = 1; function g() { return  v; } } catch (e) { return show(e); } }
function readClosureMul() { try { g(); let v = 1; function g() { return 2 *  v; } } catch (e) { return show(e); } }
function readClosureStore() { try { g(); let v = 1; function g() { const o = {}; o.x =   v; } } catch (e) { return show(e); } }
function readClosureArg() { try { g(); let v = 1; function g() { foo(1,   v); } } catch (e) { return show(e); } }
function readHeritage() { try { class C extends (C, Object) {} } catch (e) { return show(e); } }
function writeLocal() { try { (function () { 'use strict'; v  = 1; let v; })(); } catch (e) { return show(e); } }
function writeClosure() { try { f(); let v; function f() { v  = 1; } } catch (e) { return show(e); } }
function writeCompound() { try { v  += 1; let v = 1; } catch (e) { return show(e); } }
function writeUpdate() { try { v++; let v = 1; } catch (e) { return show(e); } }
function writeConst() { try { const c = 1; c  = 2; } catch (e) { return show(e); } }
function writeConstClosure() { try { const c = 1; (() => { c  = 2; })(); } catch (e) { return show(e); } }
function thisStore() { class D extends B { constructor() { this.x = 1; super(); } } try { new D(); } catch (e) { return show(e); } }
function thisAdd() { class D extends B { constructor() { const a = 1 +   this.x; super(); } } try { new D(); } catch (e) { return show(e); } }
function thisArg() { class D extends B { constructor() { foo(  this); super(); } } try { new D(); } catch (e) { return show(e); } }
function thisArrow() { class D extends B { constructor() { const f = () =>   this; f(); super(); } } try { new D(); } catch (e) { return show(e); } }
function thisTry() { class D extends B { constructor() { try { this; } finally { } } } try { new D(); } catch (e) { return show(e); } }
function thisTemplate() { const o = { toString() { throw new Error('t'); }, m() { const s = `a${this}`; return s; } }; try { o.m(); } catch (e) { return show(e); } }
function retBare() { class D extends B { constructor() { return; } } try { new D(); } catch (e) { return show(e); } }
function retUndef() { class D extends B { constructor() { return undefined; } } try { new D(); } catch (e) { return show(e); } }
function retAfterCall() { class D extends B { constructor() { foo(); return; } } try { new D(); } catch (e) { return show(e); } }
function retInIf() { class D extends B { constructor() { if (1) { return; } foo(); } } try { new D(); } catch (e) { return show(e); } }
function retPrimitive() { class D extends B { constructor() { return 1; } } try { new D(); } catch (e) { return show(e); } }
function retFinallySuper() { class D extends B { constructor() { try { return; } finally { super(); } } } try { return new D() instanceof D; } catch (e) { return show(e); } }
function retArrowThis() { class D extends B { constructor() { const f = () => this; return; } } try { new D(); } catch (e) { return show(e); } }
function fallEmpty() { class D extends B { constructor() { } } try { new D(); } catch (e) { return show(e); } }
function fallParams(x) { class D extends B { constructor(a) { } } try { new D(); } catch (e) { return show(e); } }
function fallCall() { class D extends B { constructor() { foo(); } } try { new D(); } catch (e) { return show(e); } }
function fallDecl() { class D extends B { constructor() { const x = 1; } } try { new D(); } catch (e) { return show(e); } }
function fallIf() { class D extends B { constructor() { if (0) super(); } } try { new D(); } catch (e) { return show(e); } }
function superTwice() { class D extends B { constructor() { super(); super(); } } try { new D(); } catch (e) { return show(e); } }
function superTwiceArrow() { class D extends B { constructor() { const f = () => super(); f(); f(); } } try { new D(); } catch (e) { return show(e); } }
function declConst() { try { const s = `${thrower}`; } catch (e) { return show(e); } }
function declSecond() { try { let a = 1, b = `${thrower}`; } catch (e) { return show(e); } }
function declVar() { try { var x = `${thrower}`; } catch (e) { return show(e); } }
function declFor() { try { for (let i = `${thrower}`; ;) break; } catch (e) { return show(e); } }
function superNull() { class D extends B { constructor() { super(); } } Object.setPrototypeOf(D, null); try { new D(); } catch (e) { return show(e); } }
function superObj() { class D extends B { constructor() { super(); } } Object.setPrototypeOf(D, {}); try { new D(); } catch (e) { return show(e); } }
function superAnon() { const D = [class extends B { constructor() { super(); } }][0]; Object.setPrototypeOf(D, null); try { new D(); } catch (e) { return show(e); } }
function superDefault() { class D extends B {} Object.setPrototypeOf(D, Math.max); try { new D(); } catch (e) { return show(e); } }
function superArrow() { class D extends B { constructor() { (() => super())(); } } Object.setPrototypeOf(D, null); try { new D(); } catch (e) { return show(e); } }
function heritageNum() { try { class D extends 1 {} } catch (e) { return show(e); } }
function heritageProto() { function F() {} F.prototype = 1; try { class D extends F {} } catch (e) { return show(e); } }
function writeTDZConst() { try { c = 1; const c = 2; } catch (e) { return show(e); } }
function writeTDZConstClosure() { try { f(); const c = 2; function f() { c  = 1; } } catch (e) { return show(e); } }
function superProp() { class D extends B { constructor() { super.x; super(); } } try { new D(); } catch (e) { return show(e); } }
function superPropArrow() { class D extends B { constructor() { const f = () =>   super.x; f(); super(); } } try { new D(); } catch (e) { return show(e); } }
function superPropStore() { let ran = false; class D extends B { constructor() { super.x =  (ran = true); super(); } } try { new D(); } catch (e) { return show(e) + " ran " + ran; } }
function superPropCompound() { class D extends B { constructor() { super.x  += 1; super(); } } try { new D(); } catch (e) { return show(e); } }
function superPropUpdate() { class D extends B { constructor() { super.x ++; super(); } } try { new D(); } catch (e) { return show(e); } }
function superPropPattern() { class D extends B { constructor() { [super.x] = [1]; super(); } } try { new D(); } catch (e) { return show(e); } }
function driver(f) { return f(); }
const cases = [readRet, readAdd, readComma, readSelf, readDefault, readTypeof, readClosure, readClosureMul,
  readClosureStore, readClosureArg, readHeritage, writeLocal, writeClosure, writeCompound, writeUpdate, writeConst,
  writeConstClosure, thisStore, thisAdd, thisArg, thisArrow, thisTry, thisTemplate, retBare, retUndef, retAfterCall,
  retInIf, retPrimitive, retFinallySuper, retArrowThis, fallEmpty, fallParams, fallCall, fallDecl, fallIf,
  superTwice, superTwiceArrow, declConst, declSecond, declVar, declFor, superNull, superObj, superAnon, superDefault,
  superArrow, heritageNum, heritageProto, writeTDZConst, writeTDZConstClosure, superProp, superPropArrow,
  superPropStore, superPropCompound, superPropUpdate, superPropPattern];
for (let round = 0; round < 2; round++) {
  for (const f of cases) {
    let s;
    try { s = driver(f); } catch (e) { s = 'THROW ' + e.message; }
    out.push(f.name + ': ' + s);
  }
}
if (typeof process === 'object') console.log(out.join('\n'));
