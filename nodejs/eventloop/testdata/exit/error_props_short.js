// A stack with no frames is bracketed, and short properties stay on its line.
setTimeout(() => {
  const e = new RangeError('short');
  e.stack = 'my stack text';
  e.code = 'E1';
  throw e;
});
