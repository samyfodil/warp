// 'uncaughtException' gets an unhandled rejection with origin 'unhandledRejection'.
process.on('uncaughtException', (e, o) => print('caught', e.name, e.code, e.message, o));
Promise.reject(7);
setTimeout(() => print('still running'));
