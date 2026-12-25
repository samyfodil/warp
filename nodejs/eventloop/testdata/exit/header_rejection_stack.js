// A fatal rejection with an Error whose stack was set: no throw and no frame of its own places it,
// so the header is where node reports it from, promises.js calling triggerUncaughtException.
const e = new Error('fatal rej');
e.stack = 'Error: fatal rej\n    at main (main.js:1:1)';
Promise.reject(e);
