// A fatal exception exits with 1, or with the exitCode an 'exit' listener sets.
process.on('exit', (c) => { print('exit', c, process.exitCode); process.exitCode = 9; });
setTimeout(() => { const e = new Error('x'); e.stack = 'Error: x'; throw e; });
