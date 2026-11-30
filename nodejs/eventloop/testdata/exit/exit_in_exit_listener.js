// process.exit() in an 'exit' listener exits at once with its code.
process.on('exit', (c) => { print('exit 1', c); process.exit(6); });
process.on('exit', (c) => print('exit 2', c));
setTimeout(() => process.exit(2));
