process.on('exit', (c) => print('exit', c, process._exiting));
setTimeout(() => { process.exit(12); });
