// An 'uncaughtException' listener that throws: fatal, exit code 7.
process.on('uncaughtException', (e, o) => {
  print('caught', e.message, o);
  const again = new Error('again');
  again.stack = 'Error: again\n    at handler (h.js:1:1)';
  throw again;
});
process.on('exit', (c) => print('exit event', c));
setTimeout(() => { throw new Error('first'); });
