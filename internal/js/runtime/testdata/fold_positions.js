// A call the compiler folds to one instruction (arr.push(x), s.charCodeAt(i), the Math, Array.isArray
// and Number predicate folds) has the call's position on that instruction, as a call has: a call or
// construct in its arguments keeps its own, and a frame the fold's own call runs reports the fold's.
var out = [];
const at = (e) => e.stack.split('\n').slice(1, 3).map((l) => l.replace(/^.*:(\d+):(\d+)\)?$/, '$1:$2')).join(' ');
const own = { push() { throw new Error('own'); } };
function f() {
  const a = [];
  let e;
  a.push(new Error('push'));
  out.push('push ' + at(a[0]));
  'abc'.charCodeAt((e = new Error('charCodeAt'), 0));
  out.push('charCodeAt ' + at(e));
  Math.floor((e = new Error('floor'), 1.5));
  out.push('floor ' + at(e));
  Math.max(1, (e = new Error('max'), 2));
  out.push('max ' + at(e));
  Array.isArray(e = new Error('isArray'));
  out.push('isArray ' + at(e));
  Number.isNaN((e = new Error('isNaN'), 1));
  out.push('isNaN ' + at(e));
  try {
    own.push(new Error('arg').stack);
  } catch (x) {
    out.push('own ' + at(x));
  }
}
for (let i = 0; i < 3; i++) f();
async function g() {
  const a = [];
  a.push(await (async () => { await null; return new Error('await'); })());
  out.push('await ' + at(a[0]));
}
g();

if (typeof process === 'object') process.on('beforeExit', () => console.log(out.join('\n')));
