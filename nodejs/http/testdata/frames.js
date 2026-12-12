// The http and events frames under a request's handlers, as node's stack traces show them: the
// request listener, a custom IncomingMessage's constructor, a body chunk pushed as it arrives, the
// end, an aborted request, and a parse error.
const http = require('http');
const net = require('net');

const frames = () => new Error().stack.split('\n').slice(1).map((l) => l.trim())
  .filter((l) => l.includes('(node:_http_') || l.includes('(node:events:')).join(' | ');

class Message extends http.IncomingMessage {
  constructor(socket) {
    super(socket);
    print('constructor', frames());
  }
}

let handler;
const server = http.createServer({ IncomingMessage: Message }, (req, res) => handler(req, res));
server.on('clientError', (err, socket) => {
  print('clientError', err.code, frames());
  socket.destroy();
});

function send(...parts) {
  return new Promise((resolve) => {
    const s = net.connect(server.address().port, async () => {
      for (const p of parts.slice(0, -1)) {
        s.write(p);
        await new Promise((r) => setTimeout(r, 30));
      }
      s.end(parts[parts.length - 1]);
    });
    s.resume();
    s.on('close', resolve);
  });
}

server.listen(0, async () => {
  handler = (req, res) => {
    print('request', frames());
    req.on('data', (d) => print('data', String(d), frames()));
    req.on('end', () => {
      print('end', frames());
      res.end('ok');
    });
  };
  await send('POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 6\r\nConnection: close\r\n\r\n', 'abc', 'def');

  handler = (req) => {
    req.on('aborted', () => print('aborted', frames()));
    req.on('close', () => print('close', req.aborted));
  };
  await new Promise((resolve) => {
    const s = net.connect(server.address().port, () => {
      s.write('POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 10\r\n\r\nabc');
      setTimeout(() => s.destroy(), 30);
    });
    s.on('close', () => setTimeout(resolve, 30));
  });

  await send('BAD\r\n\r\n');
  server.close();
});
