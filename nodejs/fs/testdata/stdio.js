// fds 0, 1 and 2 are the process's own: fs reads, writes and stats them, process.stdout and
// process.stderr write to them, and closing one frees its number for the next open, as the OS
// does. (Run with stdin, stdout and stderr all pipes or sockets, stdin empty.)
const fs = require('fs');
fs.writeSync(1, 'to stdout via fd 1\n');
fs.writeSync(2, 'to stderr via fd 2\n');
fs.writeSync(1, Buffer.from('bytes to fd 1\n'));
fs.writeSync(1, 'string, null position\n', null, 'utf8');
print('stdio fds', process.stdin.fd, process.stdout.fd, process.stderr.fd);
print('read stdin', fs.readSync(0, Buffer.alloc(16), 0, 16, null));
print('readFileSync(0)', JSON.stringify(fs.readFileSync(0, 'utf8')));
for (const fd of [0, 1, 2]) {
  const st = fs.fstatSync(fd);
  print('fstat', fd, st.isFIFO() || st.isSocket(), st.isFile(), typeof st.ino);
}
process.stdout.write('stdout.write\n');
process.stderr.write('stderr.write\n');
print('returns', process.stdout.write(''), process.stdout.write('68690a', 'hex'), process.stderr.write(Buffer.from('buf\n')));
process.stdout.write('with a callback\n', (...args) => print('write callback', args.length, args[0]));
print('after the write');
try {
  process.stdout.write(42);
} catch (e) {
  print(e.code, e.message);
}
fs.closeSync(0);
const fd = fs.openSync(__filename, 'r');
print('reopened as', fd);
print('fstat of it is this file', fs.fstatSync(fd).size === fs.statSync(__filename).size);
fs.closeSync(fd);
try {
  fs.fstatSync(0);
} catch (e) {
  print(e.code, e.syscall);
}
try {
  fs.closeSync(0);
} catch (e) {
  print(e.code, e.syscall);
}
