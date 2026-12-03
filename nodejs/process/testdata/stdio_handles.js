// process.stdin, process.stdout and process.stderr on pipes are net.Socket streams over pipe_wrap
// Pipe handles, as node builds them: the handles, the active resources they show, and what ending
// stdout does to later writes. (Run with stdin, stdout and stderr pipes.)
const net = require('net');
const err = (...a) => process.stderr.write(a.join(' ') + '\n');
print('sockets', process.stdin instanceof net.Socket, process.stdout instanceof net.Socket, process.stderr instanceof net.Socket);
print('names', process.stdin._handle.constructor.name, process.stdout._handle.constructor.name);
print('types', process.stdout._type, process.stderr._type, process.stdout._isStdio);
print('directions', process.stdin.readable, process.stdin.writable, process.stdout.readable, process.stdout.writable);
print('stdin paused', process.stdin.isPaused(), process.stdin.readableFlowing);
print('active', JSON.stringify(process.getActiveResourcesInfo()), JSON.stringify(process._getActiveHandles().map((h) => h.constructor.name)));
process.stdout.on('error', (e) => err('error', e.code, e.syscall));
process.stdout.once('finish', () => {
  err('finish', process.stdout.writableFinished, process.stdout.writable);
  err('write after end', process.stdout.write('after\n'));
});
process.stdout.end();
err('ended', process.stdout.writableEnded);
