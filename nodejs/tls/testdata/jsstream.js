// A TLS socket over a JS duplex sits on node's JSStream, whose calls into JS are under a TryCatch:
// a throw from the duplex's write is reported as an uncaught exception once the write's callback
// scope has closed, and the write fails.
const tls = require('tls');
const { Duplex } = require('stream');
const { executionAsyncId } = require('async_hooks');

let writeId;
process.on('uncaughtException', (e) => {
  print('uncaught', e.message, 'in the write scope', executionAsyncId() === writeId);
});
const duplex = new Duplex({
  read() {},
  write() {
    writeId = executionAsyncId();
    throw new Error('write');
  },
});
const s = tls.connect({ socket: duplex, rejectUnauthorized: false });
s.on('error', (e) => print('error', e.code, e.message));
s.on('close', () => print('close'));
