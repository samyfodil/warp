// An async function that throws, never awaited.
async function f() {
  const e = new RangeError('in async');
  e.stack = 'RangeError: in async\n    at f (f.js:1:1)';
  throw e;
}
f();
