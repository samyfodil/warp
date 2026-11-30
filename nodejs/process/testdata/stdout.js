// process.stdout and process.stderr as streams on pipes: Writable instances whose writes land
// synchronously, in order with print (console.log), strings in any encoding and Buffers, write
// callbacks, the writable* state, piping and pipeline into stdout (which does not close it), and
// writing an invalid chunk. (Run with stdin, stdout and stderr pipes.)
const { Writable, Readable, pipeline } = require('stream');

const out = process.stdout;
print('stdout', out instanceof Writable, out.fd, out._type, out._isStdio, out.isTTY, out.writable);
print('stderr', process.stderr instanceof Writable, process.stderr.fd, process.stderr._type);
print('same object', process.stdout === out);
out.write('plain\n');
out.write(Buffer.from('buffer\n'));
out.write('6865780a', 'hex');
print('returns', out.write(''), out.writableLength, out.writableHighWaterMark);
out.write('with cb\n', (err) => print('write cb', err));
print('after write with cb');
process.stderr.write('to stderr\n');
try {
  out.write(42);
} catch (e) {
  print('invalid chunk', e.code);
}
out.cork();
out.write('corked 1 ');
out.write('corked 2\n');
out.uncork();

Readable.from(['piped ', 'into ', 'stdout\n']).pipe(out).once('unpipe', () => {
  print('unpiped, stdout writable', out.writable);
  pipeline(Readable.from(['pipeline ', 'too\n']), out, (err) => {
    print('pipeline done', err, out.writable, out.destroyed);
    out.write('still writable\n');
    out.end('end\n');
    out.on('finish', () => {
      print('finish', out.writableEnded);
      process.stderr.write('last on stderr\n');
    });
  });
});
