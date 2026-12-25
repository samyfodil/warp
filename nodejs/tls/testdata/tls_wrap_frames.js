// _tls_wrap's frames under receivers other than its own classes: tls.Server and TLSSocket run as
// functions on another object (https.Server's FunctionPrototypeCall, old-style subclasses), their
// prototype methods on subclasses, named as V8 infers them (Server.setSecureContext,
// Server.<computed>), and setOptions, an anonymous function inside deprecate().
'use strict';
const tls = require('tls');
const https = require('https');
const EE = require('events');

// frames are a stack's frames from the first that is not this file's to the next that is.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('tls_wrap_frames.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (label, f) => {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, e.name, e.code, frames(e));
  }
};
const alpn = { ALPNCallback() {}, ALPNProtocols: ['h2'] };

show('https.createServer', () => https.createServer(alpn));
show('https.Server', () => https.Server(alpn));
show('new https.Server', () => new https.Server(alpn));
function OldServer(options) {
  tls.Server.call(this, options);
}
Object.setPrototypeOf(OldServer.prototype, tls.Server.prototype);
show('old-style Server', () => new OldServer(alpn));
class MyServer extends tls.Server {}
show('class Server', () => new MyServer(alpn));
show('Server on {}', () => tls.Server.call({}, alpn));

const server = new MyServer();
show('setSecureContext', () => server.setSecureContext(5));
show('addContext', () => server.addContext('a.com', 5));
show('captureRejection', () => server[EE.captureRejectionSymbol](new Error('x'), 'secureConnection', {
  destroy() {
    throw new Error('destroy');
  },
}));
process.noDeprecation = true;
show('setOptions', () => server.setOptions());

function OldSocket(options) {
  tls.TLSSocket.call(this, null, options);
}
Object.setPrototypeOf(OldSocket.prototype, tls.TLSSocket.prototype);
show('old-style TLSSocket', () => new OldSocket({ enableTrace: 5 }));
class MySocket extends tls.TLSSocket {}
const socket = new MySocket();
show('setServername', () => socket.setServername(5));
show('setSession', () => socket.setSession(5));
show('exportKeyingMaterial', () => socket.exportKeyingMaterial('x'));
socket.destroy();
