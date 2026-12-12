// process.stdin, stdout and stderr on a terminal: tty.ReadStream and tty.WriteStream, net.Sockets
// over TTY handles. Their shape, the window size, writes and their callbacks, raw mode on and off,
// and a typed line read from stdin, after which pause() lets the process end.
const tty = require('tty');
const net = require('net');
const { stdin, stdout, stderr } = process;

print('isatty', stdout.isTTY, stderr.isTTY, stdin.isTTY, tty.isatty(0), tty.isatty(1), tty.isatty(2),
      tty.isatty(99), tty.isatty(-1), tty.isatty(1.5));
print('classes', stdout instanceof tty.WriteStream, stdout instanceof net.Socket,
      stdin instanceof tty.ReadStream, stdin instanceof net.Socket, stdout._handle.constructor.name,
      stdin._handle.constructor.name, stdout._type, stdout.fd, stderr.fd, stdin.fd);
print('size', stdout.columns, stdout.rows, JSON.stringify(stdout.getWindowSize()),
      stdout.getColorDepth(), stdout.hasColors(), stdout.hasColors(256));
print('state', stdout.writable, stdout.readable, stdout.allowHalfOpen, stdout.writableHighWaterMark,
      stdout._handle.writeQueueSize, stdin.readable, stdin.isRaw, stdin.readableHighWaterMark);
print('handles', typeof stdout._handle.getWindowSize, typeof stdin._handle.setRawMode,
      typeof stdout._handle.fd, typeof stdin._handle.fd);

stdout.write('plain write\n', () => print('write cb'));
stderr.write('to stderr\n');
console.error('console.error %d', 2);
stdin.setRawMode(true);
print('raw', stdin.isRaw);
stdin.setRawMode(false);
print('cooked', stdin.isRaw);

try {
  new tty.WriteStream(-1);
} catch (e) {
  print('bad fd', e.code);
}

stdin.setEncoding('utf8');
stdin.once('data', (d) => {
  print('data', JSON.stringify(d));
  stdin.pause();
});
process.on('exit', (code) => print('exit', code));
