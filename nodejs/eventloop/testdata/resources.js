// process.getActiveResourcesInfo(), _getActiveHandles() and _getActiveRequests(): the loop's pending
// requests and referenced handles by node's names, then its referenced timers and immediates.
const net = require('net');
const dns = require('dns');
const show = (tag) => print(tag, JSON.stringify(process.getActiveResourcesInfo()),
  JSON.stringify(process._getActiveHandles().map((h) => h.constructor.name)),
  JSON.stringify(process._getActiveRequests().map((r) => r.constructor.name)));
show('start');
const t = setTimeout(() => {}, 1000);
setImmediate(() => {});
show('timers');
t.unref();
show('unref');
clearTimeout(t);
const { port1, port2 } = new MessageChannel();
port1.on('message', () => {});
show('port');
port1.close();
port2.close();
// The timer starts from the check phase, so the immediate and the port's close are behind it even
// when the loop is held up past its 20ms before its first iteration (a loaded machine), in node too.
setImmediate(() => setTimeout(() => dns.lookup('localhost', () => {
  show('lookup done');
  const srv = net.createServer((s) => { s.pause(); s.on('close', () => { show('peer closed'); }); });
  srv.listen(0, '127.0.0.1', () => {
    show('listening');
    const c = net.connect(srv.address().port, '127.0.0.1', () => {
      show('connected');
      c.write(Buffer.alloc(64 << 20));
      show('writing');
      c.destroy();
      srv.close(() => show('server closed'));
      show('closing');
    });
    c.on('error', () => {});
    show('connecting');
  });
}) && show('lookup'), 20));
