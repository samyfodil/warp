// internal/worker/io: MessagePort's prototype over NodeEventTarget (its properties, ref, unref,
// hasRef, close with a callback, its message events and inspect), how listeners ref and unref a
// port, receiveMessageOnPort, markAsUncloneable, BroadcastChannel (its members, errors and their
// frames, inspect) and a worker's stdio streams.
const util = require('util');
const { MessageChannel, MessagePort, BroadcastChannel, receiveMessageOnPort, markAsUncloneable, Worker } =
  require('worker_threads');

const frames = (e) => e.stack.split('\n').slice(1, 4).filter((l) => !l.includes(__filename)).map((l) => l.trim()).join(' | ');
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', frames(e));
  }
};
const desc = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const v = 'value' in d ? d.value : d.get;
  const fn = typeof v === 'function' ? `${v.name}/${v.length}` : typeof v;
  return `${String(k)}:${fn}:${d.enumerable ? 'e' : ''}${d.writable ? 'w' : ''}${d.configurable ? 'c' : ''}`;
}).join(' ');

print('MessagePort', desc(MessagePort));
print('MessagePort.prototype', desc(MessagePort.prototype));
print('chain', Object.getPrototypeOf(MessagePort).name, Object.getPrototypeOf(MessagePort.prototype).constructor.name);
print('BroadcastChannel', desc(BroadcastChannel));
print('BroadcastChannel.prototype', desc(BroadcastChannel.prototype));
print('functions', receiveMessageOnPort.name, receiveMessageOnPort.length, markAsUncloneable.name, markAsUncloneable.length);
print('inspect prototype', util.inspect(MessagePort.prototype, { depth: 0 }).split('\n')[0]);

const { port1, port2 } = new MessageChannel();
print('port', util.inspect(port1));
print('hasRef new', port1.hasRef());
const onmsg = () => {};
port1.on('message', onmsg);
print('hasRef listening', port1.hasRef(), util.inspect(port1));
port1.off('message', onmsg);
print('hasRef removed', port1.hasRef());
port1.addEventListener('message', onmsg);
print('hasRef event listener', port1.hasRef());
port1.removeEventListener('message', onmsg);
print('hasRef event listener removed', port1.hasRef());
t('hasRef on object', () => MessagePort.prototype.hasRef.call({}));
t('hasRef on port proto', () => MessagePort.prototype.hasRef());
t('close on object', () => MessagePort.prototype.close.call({}));
t('new MessagePort', () => new MessagePort());
{
  // A port whose oninit throws fails the channel: the error, not a channel without ports.
  const unref = MessagePort.prototype.unref;
  let calls = 0;
  MessagePort.prototype.unref = function () {
    if (++calls === 2) throw new Error('second port');
    return unref.call(this);
  };
  t('second port fails', () => new MessageChannel());
  MessagePort.prototype.unref = unref;
  print('unref calls', calls);
}

port2.postMessage({ a: 1 });
port2.postMessage('two');
print('receive', JSON.stringify(receiveMessageOnPort(port1)), JSON.stringify(receiveMessageOnPort(port1)), receiveMessageOnPort(port1));
t('receive non-port', () => receiveMessageOnPort({}));
t('receive nothing', () => receiveMessageOnPort());

const plain = { x: 1 };
markAsUncloneable(plain);
markAsUncloneable(5);
markAsUncloneable(null);
t('clone marked', () => structuredClone(plain));
t('post marked', () => port2.postMessage(plain));
const fn = function f() {};
markAsUncloneable(fn);
print('marked function', typeof fn);

t('new BroadcastChannel()', () => new BroadcastChannel());
t('BroadcastChannel()', () => BroadcastChannel('x'));
const bc = new BroadcastChannel({ toString() { return 'io-chan'; } });
print('bc', bc.name, util.inspect(bc), util.inspect({ bc }, { depth: 0 }), util.inspect(bc, { depth: -1 }));
t('name on object', () => Object.getOwnPropertyDescriptor(BroadcastChannel.prototype, 'name').get.call({}));
t('postMessage()', () => bc.postMessage());
t('postMessage on object', () => bc.postMessage.call({}, 1));
t('ref on object', () => bc.ref.call({}));
t('unref on object', () => bc.unref.call({}));
t('close on object', () => bc.close.call({}));
t('inspect on object', () => bc[util.inspect.custom].call({}));
print('ref returns', bc.ref() === bc, bc.unref() === bc);
// Frames over receivers of the class's prototype and primitives: a getter and a symbol method are
// named bare, MessagePort's assigned functions by their inferred names.
const fakeBC = Object.create(BroadcastChannel.prototype);
t('fake name', () => fakeBC.name);
t('fake inspect', () => fakeBC[util.inspect.custom](1, {}));
t('fake postMessage', () => fakeBC.postMessage(1));
t('fake close', () => fakeBC.close());
t('ref on number', () => BroadcastChannel.prototype.ref.call(5));
const fakePort = Object.create(MessagePort.prototype);
t('fake hasRef', () => fakePort.hasRef());
t('fake port close', () => fakePort.close());
t('hasRef on undefined', () => MessagePort.prototype.hasRef.call(undefined));
print('inspect fake port', util.inspect(fakePort, { depth: 0 }) === util.inspect(fakePort, { customInspect: false, depth: 0 }));
print('inspect depth', util.inspect(bc, { depth: 0 }), util.inspect([[bc]], { depth: 1 }));
const bc2 = new BroadcastChannel('io-chan');
print('receive bc', JSON.stringify(receiveMessageOnPort(bc2)));
bc.close();
bc.close();
print('closed', util.inspect(bc), bc.ref() === bc);
t('postMessage closed', () => bc.postMessage(1));
t('receive closed bc', () => receiveMessageOnPort(bc));

const events = [];
port1.onmessage = (e) => {
  events.push(`${e.constructor.name} ${e.type} ${JSON.stringify(e.data)} ${e.ports.length} ${e.ports[0] instanceof MessagePort}`);
  port1.onmessage = null;
  port1.close(function () { events.push(`close cb ${this === port1} ${arguments.length}`); });
  port1.on('close', (...a) => events.push(`close event ${a.length}`));
};
const { port1: carried } = new MessageChannel();
port2.postMessage('with port', [carried]);
const order = [];
const c = new MessageChannel();
c.port1.on('close', () => order.push('port1 close'));
c.port2.on('close', () => order.push('port2 close'));
c.port1.close(() => order.push('port1 cb'));
c.port1.close(() => order.push('port1 cb again'));

bc2.onmessage = (e) => events.push(`bc ${e.constructor.name} ${e.data} ${e.ports.length}`);
const bc3 = new BroadcastChannel('io-chan');
bc3.postMessage('hello');

const w = new Worker(`
  const { parentPort } = require('worker_threads');
  const names = [process.stdin, process.stdout, process.stderr].map((s) => s.constructor.name + ':' + Object.getPrototypeOf(s.constructor).name);
  process.stdout.write('out ' + names.join(' ') + '\\n');
  process.stderr.write('err\\n');
  let got = '';
  process.stdin.setEncoding('utf8');
  process.stdin.on('data', (d) => { got += d; });
  process.stdin.on('end', () => parentPort.postMessage(['stdin', got]));
`, { eval: true, stdin: true, stdout: true, stderr: true });
let out = '';
let err = '';
w.stdout.setEncoding('utf8').on('data', (d) => { out += d; });
w.stderr.setEncoding('utf8').on('data', (d) => { err += d; });
w.stdin.write('to ');
w.stdin.end('worker');
w.on('message', (m) => events.push(m.join(' ')));
w.on('exit', (code) => {
  setTimeout(() => {
    bc2.close();
    bc3.close();
    print('events', events.join('\n  '));
    print('order', order.join(', '));
    print('closed port', util.inspect(c.port1).split('\n').slice(1, 3).map((l) => l.trim()).join(' '));
    print('worker exit', code, JSON.stringify(out), JSON.stringify(err), w.stdout.constructor.name, w.stdin.constructor.name);
  }, 20);
});
