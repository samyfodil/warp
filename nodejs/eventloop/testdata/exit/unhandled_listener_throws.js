// An 'unhandledRejection' listener that throws raises an uncaught exception.
process.on('unhandledRejection', (r) => { print('unh', r); throw new Error('in unh'); });
process.on('uncaughtException', (e, o) => print('caught', e.message, o));
Promise.reject(1);
