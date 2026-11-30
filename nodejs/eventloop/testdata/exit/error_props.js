// The error's own enumerable properties follow its stack, as util.inspect shows them.
setTimeout(() => {
  const e = new Error('props');
  e.code = 'ECODE';
  e.num = 3;
  e.stack = 'Error: props\n    at fake (x.js:1:1)';
  throw e;
});
