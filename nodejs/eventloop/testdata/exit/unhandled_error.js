// An unhandled rejection with an Error: the error itself is the uncaught exception.
process.on('exit', (c) => print('exit', c, process.exitCode));
const e = new Error('fatal rej');
e.stack = 'Error: fatal rej\n    at main (main.js:1:1)';
Promise.reject(e);
