// lib/http.js: the module's keys and their shapes, createServer, request and get, setMaxIdleHTTPParsers,
// METHODS, maxHeaderSize and globalAgent, and the frames http.js's own functions leave in the errors
// and callbacks that pass through them.
const http = require('http');
const util = require('util');
const { Agent } = http;

process.noDeprecation = true;

const keep = (l) => l.includes('node:http:') || l.includes('node:_http_');
const where = (l) => l.trim().replace(/^at /, '');
const err = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message.split('\n')[0], '|',
      e.stack.split('\n').slice(1).filter(keep).map(where).join(' | '));
  }
};

print(Object.keys(http).join());
for (const k of Object.keys(http)) {
  const d = Object.getOwnPropertyDescriptor(http, k);
  const v = d.get ? undefined : d.value;
  const t = typeof v === 'function' ? `function ${v.name}/${v.length}` : typeof v;
  print(k, t, d.get ? 'get' : '', d.set ? 'set' : '', d.enumerable, d.configurable, d.writable);
}
for (const k of ['maxHeaderSize', 'globalAgent', 'WebSocket', 'CloseEvent', 'MessageEvent']) {
  const d = Object.getOwnPropertyDescriptor(http, k);
  print(k, d.get.name, d.get.length, d.set && d.set.name, d.set && d.set.length);
}
print(http.METHODS.join());
print(Object.isFrozen(http.METHODS), Array.isArray(http.METHODS), http.METHODS === http.METHODS);
print(http.maxHeaderSize, http.globalAgent instanceof Agent, http.globalAgent.keepAlive, http.globalAgent.options.timeout);
const saved = http.globalAgent;
const mine = new Agent();
http.globalAgent = mine;
print(http.globalAgent === mine, require('_http_agent').globalAgent === mine);
http.globalAgent = saved;
print(http.createServer.name, http.createServer.length, typeof http.createServer.prototype,
  http.request.length, http.get.length, http.setMaxIdleHTTPParsers.length,
  typeof http.setMaxIdleHTTPParsers.prototype);

const s = http.createServer({ keepAliveTimeout: 1234 }, () => {});
print(s instanceof http.Server, s.keepAliveTimeout, s.listenerCount('request'));
err('createServer opts', () => http.createServer({ keepAliveTimeout: 'x' }));
err('createServer listener', () => http.createServer(null, 5));
err('createServer frames', () => http.createServer({ highWaterMark: -1 }));
err('createServer detached', () => (0, http.createServer)({ maxHeaderSize: 'x' }));

err('request opts', () => http.request({ method: 5 }));
err('request path', () => http.request({ path: 'a b' }));
err('request detached', () => (0, http.request)({ protocol: 'ftp:' }));
err('get opts', () => http.get({ method: 5 }));
err('get detached', () => (0, http.get)({ protocol: 'ftp:' }));
err('get url', () => http.get('http://[::'));

err('parsers 0', () => http.setMaxIdleHTTPParsers(0));
err('parsers str', () => http.setMaxIdleHTTPParsers('x'));
err('parsers ok', () => http.setMaxIdleHTTPParsers(2000));

const parsers = require('_http_common').parsers;
print(parsers.max, parsers.name, Object.keys(parsers).join(), typeof parsers.alloc, parsers.constructor.name);
http.setMaxIdleHTTPParsers(1000);

const trace = () => new Error().stack.split('\n').slice(1).filter(keep).map(where).join(' | ');
Object.defineProperty(parsers, 'max', {
  configurable: true, enumerable: true, get() { return 1000; },
  set(v) { print('parsers.max set', v, trace()); },
});
http.setMaxIdleHTTPParsers(7);
Object.defineProperty(parsers, 'max', { value: 1000, writable: true, enumerable: true, configurable: true });
const agentMod = require('_http_agent');
const global = agentMod.globalAgent;
Object.defineProperty(agentMod, 'globalAgent', {
  configurable: true, enumerable: true,
  get() { print('globalAgent get', trace()); return global; },
  set(v) { print('globalAgent set', v, trace()); },
});
print(http.globalAgent === global);
http.globalAgent = 'x';
Object.defineProperty(agentMod, 'globalAgent', { value: global, writable: true, enumerable: true, configurable: true });
print(Object.keys(parsers).join(), Object.keys(agentMod).join(), http.globalAgent === global);
err('new createServer', () => new http.createServer({ keepAliveTimeout: 'x' }));
print(new http.createServer() instanceof http.Server);
print(util.inspect(http, { depth: 0 }));

// The Date header's cache (internal/http's utcDate and cache), made for the first response.
const dateFrames = () => new Error().stack.split('\n').slice(1)
  .filter((l) => l.includes('node:internal/http:') || l.includes('node:_http_outgoing:')).map(where).join(' | ');
const { toUTCString, getMilliseconds } = Date.prototype;
Date.prototype.toUTCString = function() {
  print('toUTCString', dateFrames());
  Date.prototype.toUTCString = toUTCString;
  return toUTCString.call(this);
};
Date.prototype.getMilliseconds = function() {
  print('getMilliseconds', dateFrames());
  Date.prototype.getMilliseconds = getMilliseconds;
  return getMilliseconds.call(this);
};

const server = http.createServer((req, res) => {
  res.end('ok');
});
server.listen(0, () => {
  const { port } = server.address();
  const req = http.get({ port, agent: false }, (res) => {
    res.setEncoding('utf8');
    let body = '';
    res.on('data', (d) => (body += d));
    res.on('end', () => {
      print('get', res.statusCode, body, req.finished, req.method);
      const r2 = http.request({ port, method: 'POST', agent: false }, (res2) => {
        res2.resume();
        res2.on('end', () => {
          print('request', res2.statusCode, r2.method);
          server.close();
        });
      });
      r2.end();
    });
  });
  print('get returns', req instanceof http.ClientRequest, req.writableEnded, req.method);
});
