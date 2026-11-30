process.on('exit', (c) => print('exit', c));
process.nextTick(() => { const e = new Error('tick fatal'); e.stack = 'Error: tick fatal'; throw e; });
process.nextTick(() => print('next tick'));
