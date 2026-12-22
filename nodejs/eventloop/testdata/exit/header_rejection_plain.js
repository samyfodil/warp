// A fatal rejection with an object that is no native error, from an async function: the header is
// promises.js's, after a blank line, with the message right below it.
(async () => {
  await null;
  throw Object.create(Error.prototype, { message: { value: 'q' }, stack: { value: 'Error: q\n    at z (z.js:1:1)' } });
})();
