// A listener that throws, from an emit in a timer, is the timer's exception.
const EE = require('events');
const em = new EE();
em.on('x', () => { const e = new Error('listener'); e.stack = 'Error: listener\n    at x (x.js:1:1)'; throw e; });
setTimeout(() => em.emit('x'));
