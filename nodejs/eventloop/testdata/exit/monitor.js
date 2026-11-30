// uncaughtExceptionMonitor sees the error first; with no 'uncaughtException' listener it is fatal.
process.on('uncaughtExceptionMonitor', (e, o) => print('monitor', e.message, o));
process.on('exit', (c) => print('exit', c, process.exitCode));
setTimeout(() => {
  const e = new Error('mon');
  e.stack = 'Error: mon\n    at somewhere (file.js:1:1)';
  throw e;
});
