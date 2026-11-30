process.on('exit', (c) => print('exit', c, typeof process.exitCode));
process.exitCode = '5';
