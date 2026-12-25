// A getter that throws, read by a member expression of each shape inside a function: V8 reports the
// read at the property name while the chain has no call and no `?.` before it, and at the `.` or `?.`
// once it has (ParseMemberExpressionContinuation against ParseLeftHandSideContinuation); a keyed read
// is at its `[`. Each case prints the line and column of the function's frame.
const out = [];
const o = { get g() { throw new Error('g'); }, a: { get g() { throw new Error('g'); } } };
const f = () => o;
const k = 'g';
const at = (fn) => {
  try {
    fn();
    return 'ok';
  } catch (e) {
    return (/:(\d+:\d+)\)?$/.exec(String(e.stack).split('\n')[2]) || [])[1];
  }
};
function c1() { return o?.g; }
function c2() { return o.a?.g; }
function c3() { return f()?.g; }
function c4() { return f().g; }
function c5() { return o?.a.g; }
function c6() { return f()?.a.g; }
function c7() { return o?.[k]; }
function c8() { return (o?.a).g; }
function c9() { return o.a.g; }
function c10() { return f().a.g; }
function c11() { return o?.a?.g; }
function c12() { return f()[k]; }
function c13() { return f()?.[k]; }
function c14() { return o.a?.['g']; }
function c15() { return f`x`.g; }
function c17() { return (f()).g; }
function c18() { return f().a?.g; }
function c19() { const { g } = f().a; return g; }
function c20() { return f().a.g.h; }
function c21() { return o.a.g?.h; }
function c22() { return f()
  .a
  .g; }
// A super property read is at the property name too: V8 loads `this` and the home object first, and
// those take the statement's position.
const kx = 'x';
class SA {
  get g() { throw new Error('g'); }
  static get g() { throw new Error('g'); }
  m() { throw new Error('m'); }
  set x(v) { throw new Error('x'); }
  get y() { return 1; }
  set y(v) { throw new Error('y'); }
}
class SB extends SA {
  g1() { return super.g; }
  g2() { return super[k]; }
  g3() { const x =   super.g; return x; }
  g4() { return super.m(); }
  g5() { super.g; }
  g6() { return super
    .g; }
  static g7() { return super.g; }
  g8() { return () => super.g; }
  g9() { super.x =  1; }
  g10() { return super.x =  1; }
  g11() { super.y  += 1; }
  g12() { super.y ++; }
  g13() { [super.x] = [1]; }
  g14() { super[kx] = 1; }
  g15() { ++ super.y; }
  g16() { super[kx] ++; }
  g17() { super.g ++; }
  g18() { super.g  += 1; }
  g19() { ++ super[k]; }
}
const sb = new SB();
function s1() { return sb.g1(); }
function s2() { return sb.g2(); }
function s3() { return sb.g3(); }
function s4() { return sb.g4(); }
function s5() { return sb.g5(); }
function s6() { return sb.g6(); }
function s7() { return SB.g7(); }
function s8() { return sb.g8()(); }
function s9() { return sb.g9(); }
function s10() { return sb.g10(); }
function s11() { return sb.g11(); }
function s12() { return sb.g12(); }
function s13() { return sb.g13(); }
function s14() { return sb.g14(); }
function s15() { return sb.g15(); }
function s16() { return sb.g16(); }
function s17() { return sb.g17(); }
function s18() { return sb.g18(); }
function s19() { return sb.g19(); }
const sy = { get y() { return 1; }, set y(v) { throw new Error('y'); } };
function u1() { sy.y ++; }
function u2() { ++ sy.y; }
function u3() { sy.y  += 1; }
function u4() { [sy.y] = [1]; }
const ky = 'y';
function u5() { sy[ky]  --; }
function u6() { o.g ++; }
function u7() { ++ o.g; }
function u8() { o.g  += 1; }
function u9() { o[k] ++; }
function u10() { ++ sy[ky]; }
class PY {
  get #y() { return 1; }
  set #y(v) { throw new Error('py'); }
  p1() { this.#y ++; }
  p2() { ++ this.#y; }
  p3() { this.#y  += 1; }
}
const py = new PY();
function p1() { py.p1(); }
function p2() { py.p2(); }
function p3() { py.p3(); }
for (let round = 0; round < 2; round++) {
  for (const c of [c1, c2, c3, c4, c5, c6, c7, c8, c9, c10, c11, c12, c13, c14, c15, c17, c18, c19, c20, c21, c22,
    s1, s2, s3, s4, s5, s6, s7, s8, s9, s10, s11, s12, s13, s14, s15, s16, s17, s18, s19,
    u1, u2, u3, u4, u5, u6, u7, u8, u9, u10, p1, p2, p3]) {
    out.push(`${c.name} ${at(c)}`);
  }
}
if (typeof process === 'object') console.log(out.join('\n'));
