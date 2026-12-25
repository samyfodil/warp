'use strict';
// --trace-uncaught: the report of an uncaught exception ends with the stack trace its message keeps
// ("Thrown at:") in place of the hint. An error's is the one it was made with (or that
// Error.captureStackTrace took), up to 10 frames whatever Error.stackTraceLimit says; any other
// value's is the stack it was thrown on, cut at the first frame of eval code; a rejection's that is
// no error is the stack the process reports it from. Each case runs as a child of this one.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const run = (label, src, flags = []) => {
  const file = path.join(TMP, label + '.js');
  fs.writeFileSync(file, src);
  const c = spawnSync(process.execPath, ['--trace-uncaught', ...flags, file], { encoding: 'utf8' });
  print(label, 'status', c.status);
  for (const l of c.stderr.split(file).join('<file>').split(TMP).join('<TMP>').split('\n')) print('  |', l);
};
run('error', `function f() { throw new Error('e'); }
function g() { f(); }
g();`);
run('primitive', `function f() { throw 1; }
f();`);
run('object', `throw { a: 1 };`);
run('named', `throw { name: 'Nm', message: 'msg' };`);
run('rethrown', `function mk() { return new Error('made'); }
const e = mk();
function t() { throw e; }
t();`);
run('eval', `function g() { eval('throw 1'); }
g();`);
run('eval_fn', `function g() { eval('function h() { throw 2; } h()'); }
g();`);
run('function', `new Function('throw { a: 1 }')();`);
run('rejection', `Promise.reject(5);`);
run('rejection_error', `Promise.reject(new Error('pe'));`);
run('rejection_strict', `Promise.reject(5);`, ['--unhandled-rejections=strict']);
run('limit_zero', `Error.stackTraceLimit = 0;
function f() { throw new Error('z'); }
f();`);
run('limit_one', `Error.stackTraceLimit = 1;
function a() { throw new Error('one'); }
function b() { a(); }
b();`);
run('limit_none', `Error.stackTraceLimit = undefined;
function f() { throw new Error('u'); }
f();`);
run('type_error', `function f(o) { return o.x; }
function g() { return f(null); }
g();`);
run('captured', `const e = new Error('c');
function h() { Error.captureStackTrace(e); }
h();
throw e;`);
run('captured_object', `const o = { message: 'm' };
function h() { Error.captureStackTrace(o); }
h();
function t() { throw o; }
t();`);
run('builtin', `[1].forEach(function cb() { throw 2; });`);
run('timer', `setTimeout(function tick() { throw 3; }, 1);`);
run('subclass', `class E extends Error {}
function f() { throw new E('s'); }
f();`);
run('deep', `function r(n) { if (n === 0) throw new Error('deep'); r(n - 1); }
r(20);`);
run('deep_primitive', `function r(n) { if (n === 0) throw 'deep'; r(n - 1); }
r(20);`);
run('caught_first', `try { throw 7; } catch {}
function f() { throw 7; }
f();`);
run('no_extra_info', `throw 8;`, ['--no-extra-info-on-fatal-exception']);
run('report', `process.report.reportOnUncaughtException = true;
process.report.directory = ${JSON.stringify(TMP)};
process.report.filename = 'r.json';
function f() { throw new Error('rep'); }
f();`);
