// A method call whose method cannot be read or called, inside a function: V8 names the callee as the
// source has it ("s.has is not a function") and points the read at the property name, whatever the
// call compiles to (a builtin fold for a row's name and argument count, a namespace or array-method
// fold, apply, map/reduce, a regexp split, the ordinary call). Each case prints the message and the
// line and column of its frame; a getter's case prints the caller's frame under the getter's.
const out = [];
const at = (e) => {
  const lines = String(e.stack).split('\n').slice(1).map((l) => l.trim());
  const pos = (l) => (/:(\d+:\d+)\)?$/.exec(l) || [, '?'])[1];
  return /^at Object\.get /.test(lines[0] || '') ? `${pos(lines[0])} < ${pos(lines[1])}` : pos(lines[0]);
};
const run = (name, f, ...args) => {
  try {
    f(...args);
    out.push(`${name}: no throw`);
  } catch (e) {
    out.push(`${name}: ${e.constructor.name}: ${e.message} @ ${at(e)}`);
  }
};
const getter = (k) => Object.defineProperty({}, k, { get() { throw new Error('getter ' + k); } });

function pop0(s) { return s.pop(); }
function pop1(s) { return s.pop(1); }
function hasOwn1(s) { return s.hasOwnProperty('k'); }
function hasOwn0(s) { return s.hasOwnProperty(); }
function slice2(s) { return s.slice(0, 1); }
function slice1(s) { return s.slice(0); }
function indexOf1(s) { return s.indexOf('x'); }
function indexOf2(s) { return s.indexOf('x', 1); }
function shift0(s) { return s.shift(); }
function get1(s) { return s.get(1); }
function get0(s) { return s.get(); }
function set2(s) { return s.set(1, 2); }
function set1(s) { return s.set(1); }
function has1(s) { if (s.has(1)) return 1; return 0; }
function has2(s) { return s.has(1, 2); }
function hasConst(s) { const t = s.has(1); return t; }
function plain0(s) { return s.f(); }
function plain1(s) { return s.f(1); }
function plain2(s) { return s.f(1, 2); }
function nested1(s) { return s.x.has(1); }
function nested0(s) { return s.x.y(); }
function keyed1(s) { return s['has'](1); }
function keyedVar(s) { const k = 'get'; return s[k](1); }
function optParen(s) { return (s?.has)(1); }
function optParenKeyed(s) { return (s?.['get'])(1); }
function nsFloor(Math) { return Math.floor(1.5); }
function nsMax(Math) { return Math.max(1, 2); }
function forEach1(a) { a.forEach((x) => x); }
function reduce2(a) { return a.reduce((x, y) => x + y, 0); }
function apply2(o) { return o.g.apply(null, []); }
function mapReduce(a) { return a.map((x) => x).reduce((x, y) => x + y, 0); }
function split1(s) { return s.split(/,/); }
function test1(o) { return o.re.test('x'); }

const recv = [
  ['undefined', undefined],
  ['null', null],
  ['empty', {}],
  ['number', { pop: 5, hasOwnProperty: 5, slice: 5, indexOf: 5, shift: 5, get: 5, set: 5, has: 5, f: 5 }],
];
for (const f of [pop0, pop1, hasOwn1, hasOwn0, slice2, slice1, indexOf1, indexOf2, shift0, get1, get0, set2, set1, has1, has2,
  hasConst, plain0, plain1, plain2, keyed1, keyedVar, optParen, optParenKeyed]) {
  for (const [label, r] of recv) run(`${f.name} ${label}`, f, r);
}
for (const f of [pop0, hasOwn1, slice2, indexOf1, shift0, get1, set2, has1, plain1, keyed1]) {
  const k = /^(\D+?)\d*$/.exec(f.name)[1].replace('hasOwn', 'hasOwnProperty').replace('keyed', 'has').replace('plain', 'f');
  run(`${f.name} getter`, f, getter(k));
}
run('nested1 empty', nested1, {});
run('nested1 deep', nested1, { x: {} });
run('nested0 empty', nested0, {});
run('nested0 deep', nested0, { x: {} });
run('nsFloor undefined', nsFloor, undefined);
run('nsFloor empty', nsFloor, {});
run('nsMax undefined', nsMax, undefined);
run('nsMax empty', nsMax, {});
run('forEach1 undefined', forEach1, undefined);
run('forEach1 empty', forEach1, {});
run('reduce2 empty', reduce2, {});
run('apply2 empty', apply2, {});
run('apply2 undefined', apply2, { g: undefined });
run('mapReduce empty', mapReduce, {});
run('mapReduce undefined', mapReduce, undefined);
run('split1 undefined', split1, undefined);
run('split1 empty', split1, {});
run('test1 undefined', test1, {});
run('test1 empty', test1, { re: {} });

// The a.map(f).reduce(h, init) fold: a callback it calls stands under the builtin's frame, its caller at
// that call; a chain the fold declines throws as the unfused calls do.
const frames = (e) => {
  const fs = [];
  for (const l of String(e.stack).split('\n').slice(1)) {
    const t = l.trim();
    if (t.startsWith('at runStack ')) break;
    fs.push(t.replace(/ \(.*?(:\d+:\d+)?\)$/, (m, pos) => (pos ? ' ' + pos.slice(1) : ' <anonymous>'))
      .replace(/^at \S+?(:\d+:\d+)$/, 'at <anon>$1'));
  }
  return fs.join(' < ');
};
const runStack = (name, f, ...args) => {
  try {
    out.push(`${name}: ${f(...args)}`);
  } catch (e) {
    out.push(`${name}: ${e.constructor.name}: ${e.message} | ${frames(e)}`);
  }
};
function mrThrowF(a) { return a.map((x) => { if (x === 2) throw new Error('f'); return x; }).reduce((s, x) => s + x, 0); }
function mrThrowH(a) { return a.map((x) => x).reduce((s, x) => { if (x === 2) throw new Error('h'); return s + x; }, 0); }
function mrOk(a) { return a.map((x) => x * 2).reduce((s, x) => s + x, 0); }
function mrCall(a) { return a.map(String).reduce((s, x) => s + x, ''); }
for (let round = 0; round < 2; round++) {
  runStack('mrThrowF', mrThrowF, [1, 2, 3]);
  runStack('mrThrowH', mrThrowH, [1, 2, 3]);
  runStack('mrOk', mrOk, [1, 2, 3]);
  runStack('mrOk holes', mrOk, [1, , 3]);
  runStack('mrCall', mrCall, [1, 2, 3]);
  runStack('mrThrowF user map', mrThrowF, { map() { throw new Error('m'); } });
  runStack('mrOk map {}', mrOk, { map() { return {}; } });
  runStack('mrOk map undefined', mrOk, { map() {} });
  runStack('mrOk reduce getter', mrOk, { map() { return { get reduce() { throw new Error('rg'); } }; } });
  runStack('mrOk reduce 5', mrOk, { map() { return { reduce: 5 }; } });
  runStack('mrOk reduce own', mrOk, { map() { return { reduce(h, i) { return h(i, 7); } }; } });
  runStack('mrOk empty', mrOk, {});
  runStack('mrOk undefined', mrOk, undefined);
}
if (typeof process === 'object') console.log(out.join('\n'));
