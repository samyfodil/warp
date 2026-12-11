// Where a frame points when an operation in it runs user code that throws: V8's expression positions.
// An operator is at the operator; a template's ToString and a compound assignment's operation have no
// position of their own and take their operand's (an identifier's, a method's); a store is at its '='.
// Each case prints its frames, with their line and column, down to the driver that called it.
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
const bad = { valueOf() { throw new Error('v'); }, toString() { throw new Error('s'); } };
const setter = { set x(v) { throw new Error('set'); } };
function add() { try { return 1 +   bad; } catch (e) { return e.stack; } }
function addStr() { try { const a = 'x'; return a   + bad; } catch (e) { return e.stack; } }
function sub() { try { return 2 -  bad; } catch (e) { return e.stack; } }
function lt() { try { return bad <  1; } catch (e) { return e.stack; } }
function eq() { try { return bad ==  1; } catch (e) { return e.stack; } }
function neq() { try { return bad  !=  1; } catch (e) { return e.stack; } }
function neg() { try { return -  bad; } catch (e) { return e.stack; } }
function plus() { try { return + bad; } catch (e) { return e.stack; } }
function bitNot() { try { return ~  bad; } catch (e) { return e.stack; } }
function pow() { try { return 2  **  bad; } catch (e) { return e.stack; } }
function shl() { try { return 1 <<  bad; } catch (e) { return e.stack; } }
function inc() { try { let o = bad; o ++; return o; } catch (e) { return e.stack; } }
function preInc() { try { let o = bad; ++ o; return o; } catch (e) { return e.stack; } }
function nested() { try { return 1 + 2 *  bad; } catch (e) { return e.stack; } }
function nestedLeft() { try { return bad * 2 + 1; } catch (e) { return e.stack; } }
function multiLine() {
  try {
    return 1
      +
      bad;
  } catch (e) { return e.stack; }
}
function instOf() { try { return 1   instanceof { [Symbol.hasInstance]() { throw new Error('i'); } }; } catch (e) { return e.stack; } }
function inOp() { try { return bad  in {}; } catch (e) { return e.stack; } }
function addAssign() { try { let o = 1; o += bad; return o; } catch (e) { return e.stack; } }
function compoundSpaced() { try { let o = 1; o   +=     bad; return o; } catch (e) { return e.stack; } }
function compoundMember() { try { const h = { o: 1 }; h.o  *=   bad; return h; } catch (e) { return e.stack; } }
function compoundParen() { try { let o = 1; o += (  bad); return o; } catch (e) { return e.stack; } }
function compoundExpr() { try { let o = 1; o += 0 +  bad; return o; } catch (e) { return e.stack; } }
function namedSet() { try { setter.x   =  1; } catch (e) { return e.stack; } }
function keyedSet() { try { setter['x']   =  1; } catch (e) { return e.stack; } }
function key() { try { const o = {}; return o[  bad]; } catch (e) { return e.stack; } }
function keySet() { try { const o = {}; o[ bad] = 1; return o; } catch (e) { return e.stack; } }
function tmplVar() { try { const o = bad; return `a${o}b`; } catch (e) { return e.stack; } }
function tmplAfterCall() { try { const o = bad; return `a${String(1)}b${o}`; } catch (e) { return e.stack; } }
function tmplMember() { try { const h = { o: bad }; return `a${h.o}`; } catch (e) { return e.stack; } }
function tmplTwo() { try { return `${1}${  bad}`; } catch (e) { return e.stack; } }
function tmplConstLast() { try { const o = bad; return `${o}${'x'}`; } catch (e) { return e.stack; } }
function tmplLen() { try { const o = bad; return `${o}`.length; } catch (e) { return e.stack; } }
function tmplLenSeg() { try { const o = bad; return `a${o}`.length; } catch (e) { return e.stack; } }
function multiLineTmpl() {
  try {
    return `a${
      bad
    }`;
  } catch (e) { return e.stack; }
}
function tmplToString() { try { return `x${{ toString() { throw new Error('tc'); } }}y`; } catch (e) { return e.stack; } }
function tmplCall() { const f = () => new Error('call').stack; return `x${f()}y`; }
function tmplValueOf() { try { return `x${{ [Symbol.toPrimitive]() { throw new Error('tp'); } }}`; } catch (e) { return e.stack; } }
function tmplArray() { try { return `${[  bad]}`; } catch (e) { return e.stack; } }
function tmplArrayTail() { try { const o = bad; return `a${[1, o]}b`; } catch (e) { return e.stack; } }
function tmplParen() { try { const o = bad; return `${(  o)}`; } catch (e) { return e.stack; } }
function tmplNullish() { try { const o = bad; return `${o.x ??   o}`; } catch (e) { return e.stack; } }
function tmplCond() { try { const o = bad; return `${o.x ? 1 :  o}`; } catch (e) { return e.stack; } }
function tag(strs, ...vals) { return new Error('t').stack; }
function tagged() { return tag`a${1}b`; }
function taggedMulti() {
  return tag`a${
    1}b`;
}
function taggedArrow() { try { return ((s, v) => '' + v)`a${bad}`; } catch (e) { return e.stack; } }
function objVar() { try { const o = bad; const x = { a: o }; return `${x.a}`; } catch (e) { return e.stack; } }
function objLitVar() { try { const o = bad; return `${{ a: 1, b: o }.b}`; } catch (e) { return e.stack; } }
function objLitTail() { try { const o = bad; const p = 1; return `${(o, { a: p })}${o}`; } catch (e) { return e.stack; } }
function objMethod() { try { return `${{ toString() { throw new Error('m'); } }}`; } catch (e) { return e.stack; } }
function objAsyncMethod() { try { return `${{ async am() {}, toString() { throw new Error('m'); } }}`; } catch (e) { return e.stack; } }
function objArrow() { try { return `${{ f: () => 1, toString() { throw new Error('m'); }, g: x => x }}`; } catch (e) { return e.stack; } }
function objFnExpr() { try { const o = { toString: function () { throw new Error('m'); } }; return `${o}` + `${{ q: function named() {} , toString: o.toString }}`; } catch (e) { return e.stack; } }
function objGetter() { try { return `${{ get g() { return 1; }, toString() { throw new Error('m'); }, get h() { return 2; } }}`; } catch (e) { return e.stack; } }
function objConstAfter() { try { const o = bad; const p = { a: o, b: 1 }; return `${p.b}` + `${{ q: o, r: 2, toString: null }}`; } catch (e) { return e.stack; } }
function objComputed() { try { const o = bad; return `${{ ['k']: () => 1, toString: null }}` + o; } catch (e) { return e.stack; } }
function objSpread() { try { return `${{ ...{ toString() { throw new Error('m'); } } }}`; } catch (e) { return e.stack; } }
function objClass() { try { return `${{ C: class {}, toString() { throw new Error('m'); } }}`; } catch (e) { return e.stack; } }
function parenStmt() { try { const o = bad; (o) + 1; } catch (e) { return e.stack; } }
function cond() { try { const o = bad; return true ? o + 1 : 0; } catch (e) { return e.stack; } }
function ifCmp() { try { if (bad < 1) return 1; return 0; } catch (e) { return e.stack; } }
function whileCmp() { try { let i = 0; while (i++ < 3 && bad > i) {} } catch (e) { return e.stack; } }
function forCmp() { try { for (let i = 0; i   < bad; i++) {} } catch (e) { return e.stack; } }
function concatCall() { try { return 'a'.concat(bad); } catch (e) { return e.stack; } }
function stringCall() { try { return String(bad); } catch (e) { return e.stack; } }
class M extends Map { set(k, v) { throw new Error('ms'); } }
function newM() { try { new M([[1, 2]]); } catch (e) { return e.stack; } }
class M2 extends Map { constructor(it) { super(it); } set(k, v) { throw new Error('ms2'); } }
function newM2() { try { new M2([[1, 2]]); } catch (e) { return e.stack; } }
class S extends Set { add(v) { throw new Error('sa'); } }
function newS() { try { new S([1]); } catch (e) { return e.stack; } }
  const K = class extends Map { set(k, v) { throw new Error('k'); } };
function newK() { try { new K([[1, 2]]); } catch (e) { return e.stack; } }
class E extends Error {}
class F extends E { constructor() { super('f'); this.s = new Error('in').stack; } }
function newF() { return new F().s; }
function newMArgs() {
  try {
    new M(
      [[1, 2]]);
  } catch (e) { return e.stack; }
}
const iterVal = { [Symbol.iterator]() { return { next() { return { done: false, get value() { throw new Error('val'); } }; } }; } };
function f0() {}
function F0() {}
function spreadFinal() { try { f0(1,   ...iterVal); } catch (e) { return e.stack; } }
function spreadNonFinal() { try { f0(  ...iterVal, 1); } catch (e) { return e.stack; } }
function spreadTwo() { try { f0(...[], ...iterVal); } catch (e) { return e.stack; } }
function spreadNew() { try { new  F0(...iterVal); } catch (e) { return e.stack; } }
function spreadNewNonFinal() { try { new F0(1, ...iterVal, 2); } catch (e) { return e.stack; } }
function spreadSuper() { class B0 { constructor() {} } class C0 extends B0 { constructor() { super(  ...iterVal); } } try { new C0(); } catch (e) { return e.stack; } }
function spreadMethod() { const o = { m() {} }; try { o.m(...iterVal); } catch (e) { return e.stack; } }
function driver(f) { return f(); }
const cases = [add, addStr, sub, lt, eq, neq, neg, plus, bitNot, pow, shl, inc, preInc, nested, nestedLeft, multiLine,
  instOf, inOp, addAssign, compoundSpaced, compoundMember, compoundParen, compoundExpr, namedSet, keyedSet, key, keySet,
  tmplVar, tmplAfterCall, tmplMember, tmplTwo, tmplConstLast, tmplLen, tmplLenSeg, multiLineTmpl, tmplToString, tmplCall, tmplValueOf,
  tmplArray, tmplArrayTail, tmplParen, tmplNullish, tmplCond, tagged,
  taggedMulti, taggedArrow, objVar, objLitVar, objLitTail, objMethod, objAsyncMethod, objArrow, objFnExpr, objGetter,
  objConstAfter, objComputed, objSpread, objClass, parenStmt, cond, ifCmp, whileCmp, forCmp, concatCall, stringCall,
  newM, newM2, newS, newK, newF, newMArgs, spreadFinal, spreadNonFinal, spreadTwo, spreadNew, spreadNewNonFinal,
  spreadSuper, spreadMethod];
for (let round = 0; round < 2; round++) {
  for (const f of cases) {
    let s;
    try { s = driver(f); } catch (e) { s = 'THROW\n' + e.message; }
    out.push(f.name + ': ' + frames(s));
  }
}
if (typeof process === 'object') console.log(out.join('\n'));
