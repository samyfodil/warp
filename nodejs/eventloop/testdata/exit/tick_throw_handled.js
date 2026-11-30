// A tick that throws abandons the checkpoint: the ticks and promise jobs after it wait for the next.
// The next is an immediate's: a timer here would race node's own start-up time, which decides
// whether a 1 ms timer is due before the immediate fatalException queues.
process.nextTick(() => print('t1'));
process.nextTick(() => { throw new Error('tick'); });
process.nextTick(() => print('t3'));
Promise.resolve().then(() => print('p1'));
process.on('uncaughtException', (e, o) => print('caught', e.message, o));
setImmediate(() => print('immediate'));
