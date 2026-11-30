// The main module throwing, handled: the loop still runs.
process.on('uncaughtException', (e, o) => print('caught', e.message, o));
setTimeout(() => print('timeout after handled'), 5);
throw new Error('main throw');
