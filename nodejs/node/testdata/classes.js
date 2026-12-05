// Constructors lib defines with class syntax are classes: util.inspect prints [class X] or
// [class X extends Y], calling one without new throws, its prototype property is not writable, and its
// instances, prototype and inheritance chain look as node's. Constructors node's lib defines as plain
// functions stay functions.
const util = require('util');
const fs = require('fs');
const zlib = require('zlib');
const crypto = require('crypto');
const stream = require('stream');
const events = require('events');
const v8 = require('v8');
const dc = require('diagnostics_channel');
const webstreams = require('stream/web');
const { Blob, File } = require('buffer');

const head = (v) => util.inspect(v, { depth: 0 }).split('\n')[0].replace(/ \{$/, '');
const chain = (C) => {
  const out = [];
  for (let p = Object.getPrototypeOf(C); p && p !== Function.prototype; p = Object.getPrototypeOf(p)) out.push(p.name);
  return out.join('>') || '-';
};
const protoChain = (o) => {
  const out = [];
  for (let p = Object.getPrototypeOf(o); p && p !== Object.prototype; p = Object.getPrototypeOf(p)) out.push(p.constructor && p.constructor.name);
  return out.join('>') || '-';
};
const shape = ['length', 'name', 'prototype', 'arguments', 'caller'];

const dirent = () => {
  const dir = fs.mkdtempSync(require('os').tmpdir() + '/classes-');
  fs.writeFileSync(dir + '/a', '');
  const d = fs.readdirSync(dir, { withFileTypes: true })[0];
  fs.rmSync(dir, { recursive: true });
  return d;
};
const entries = [
  ['url.URL', () => URL, () => new URL('http://a/b?c#d')],
  ['url.URLSearchParams', () => URLSearchParams, () => new URLSearchParams('a=1')],
  ['url.Url', () => require('url').Url],
  ['buffer.Blob', () => Blob, () => new Blob(['x'])],
  ['buffer.File', () => File, () => new File(['x'], 'n')],
  ['util.TextEncoder', () => TextEncoder, () => new TextEncoder()],
  ['util.TextDecoder', () => TextDecoder, () => new TextDecoder()],
  ['Headers', () => Headers, () => new Headers({ a: '1' })],
  ['Request', () => Request, () => new Request('http://a/')],
  ['Response', () => Response, () => new Response('x')],
  ['FormData', () => FormData, () => new FormData()],
  ['MessageEvent', () => MessageEvent, () => new MessageEvent('m', { data: 1 })],
  ['SubtleCrypto', () => SubtleCrypto],
  ['Crypto', () => Crypto],
  ['CryptoKey', () => CryptoKey],
  ['crypto.KeyObject', () => crypto.KeyObject],
  ['crypto.X509Certificate', () => crypto.X509Certificate],
  ['diagnostics_channel.Channel', () => dc.Channel, () => dc.channel('x')],
  ['events.EventEmitter', () => events.EventEmitter, () => new events.EventEmitter()],
  ['events.EventEmitterAsyncResource', () => events.EventEmitterAsyncResource, () => new events.EventEmitterAsyncResource()],
  ['async_hooks.AsyncResource', () => require('async_hooks').AsyncResource, () => new (require('async_hooks').AsyncResource)('x')],
  ['process.allowedNodeEnvironmentFlags', () => process.allowedNodeEnvironmentFlags.constructor, () => process.allowedNodeEnvironmentFlags],
  ['fs.Dirent', () => fs.Dirent, dirent],
  ['fs.ReadStream', () => fs.ReadStream],
  ['fs.WriteStream', () => fs.WriteStream],
  ['v8.GCProfiler', () => v8.GCProfiler, () => new v8.GCProfiler()],
  ['v8.Serializer', () => v8.Serializer],
  ['v8.DefaultSerializer', () => v8.DefaultSerializer],
  ['v8.DefaultDeserializer', () => v8.DefaultDeserializer],
  ['stream.Stream', () => stream.Stream],
  ['stream.Readable', () => stream.Readable, () => new stream.Readable({ read() {} })],
  ['stream.Writable', () => stream.Writable],
  ['stream.Duplex', () => stream.Duplex],
  ['stream.Transform', () => stream.Transform],
  ['stream.PassThrough', () => stream.PassThrough],
  ['console.Console', () => console.Console],
  ['zlib.Gzip', () => zlib.Gzip],
  ['zlib.Inflate', () => zlib.Inflate],
  ['zlib.BrotliCompress', () => zlib.BrotliCompress],
  ['zlib.ZstdCompress', () => zlib.ZstdCompress],
  ['zlib.ZstdDecompress', () => zlib.ZstdDecompress],
  ['AbortController', () => AbortController, () => new AbortController()],
  ['DOMException', () => DOMException, () => new DOMException('m', 'AbortError')],
  ['EventTarget', () => EventTarget],
  ['MessageChannel', () => MessageChannel],
];
entries.push(['stream/Duplexify', () => stream.Duplex.from(async function* () {}).constructor, () => stream.Duplex.from(async function* () {})]);
entries.push(['stream/DuplexSide', () => stream.duplexPair()[0].constructor, () => stream.duplexPair()[0]]);
for (const n of Object.keys(webstreams)) {
  if (/^[A-Z]/.test(n)) entries.push(['stream/web.' + n, () => webstreams[n]]);
}
entries.push(['stream/web.ReadableStream#', () => webstreams.ReadableStream, () => new webstreams.ReadableStream()]);
entries.push(['stream/web.CompressionStream#', () => webstreams.CompressionStream, () => new webstreams.CompressionStream('gzip')]);

function describe(label, C, o) {
  const src = Function.prototype.toString.call(C);
  print(label, head(C), 'class=' + (src.startsWith('class') && src.endsWith('}')));
  if (src.startsWith('class')) {
    print(' ', C.name, C.length, 'chain=' + chain(C));
    const d = Object.getOwnPropertyDescriptor(C, 'prototype');
    print(' ', 'prototype', d && d.writable, d && d.enumerable, d && d.configurable, 'own=' + Object.getOwnPropertyNames(C).filter((k) => shape.includes(k)));
    const keys = Object.getOwnPropertyNames(C.prototype || {});
    print(' ', 'proto.first=' + keys[0], 'constructor=' + (C.prototype && C.prototype.constructor === C));
    try { C(); print(' ', 'call', 'no error'); } catch (e) { print(' ', 'call', e.constructor.name, e.message); }
  }
  if (o) print(' ', 'instance', head(o), o instanceof C, Object.prototype.toString.call(o), 'chain=' + protoChain(o));
}

for (const [label, get, make] of entries) {
  let C;
  try { C = get(); } catch (e) { print(label, 'get', e.message); continue; }
  if (typeof C !== 'function') { print(label, 'missing'); continue; }
  let o;
  if (make) {
    try { o = make(); } catch (e) { print(label, 'make', e.message); }
  }
  describe(label, C, o);
}

fs.promises.open(__filename).then(async (h) => {
  describe('fs.promises FileHandle', h.constructor, h);
  await h.close();
});
