// improveStack: a subclass that keeps the name "Error" shows its constructor's name.
class MyError extends Error {}
setTimeout(() => {
  const e = new MyError('sub');
  e.stack = 'Error: sub\n    at fake (x.js:1:1)';
  throw e;
});
