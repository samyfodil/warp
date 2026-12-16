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
for (let round = 0; round < 2; round++) {
  for (const c of [c1, c2, c3, c4, c5, c6, c7, c8, c9, c10, c11, c12, c13, c14, c15, c17, c18, c19, c20, c21, c22]) {
    out.push(`${c.name} ${at(c)}`);
  }
}
if (typeof process === 'object') console.log(out.join('\n'));
