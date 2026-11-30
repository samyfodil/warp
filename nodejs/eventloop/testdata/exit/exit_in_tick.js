// process.exit() in a tick: 'exit' with process.exitCode, and nothing after it runs.
process.on('exit', (c) => print('exit', c, process.exitCode));
process.exitCode = 4;
process.nextTick(() => { print('tick'); process.exit(); print('after'); });
setTimeout(() => print('never'));
