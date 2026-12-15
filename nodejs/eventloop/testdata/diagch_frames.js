// The frames of diagnostics_channel: the trace methods with and without subscribers, the
// subscribers' calls from publish, runStores and a store's run and transform, the argument errors,
// and require's TracingChannel.traceSync. A stack shows node's frames whole and the program's by
// name, down to the case that made it.
const dc = require('diagnostics_channel');
const fs = require('fs');
const path = require('path');
Error.stackTraceLimit = 50;

// The V8 of node 23 names a method call on a function "Function" (at Function._load); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at Module._load).
const v8Name = (l) => l.replace(/^Function\.(?=\S+ \(node:internal\/modules\/cjs\/loader:)/, 'Module.');
const frameOf = (l) => {
  if (l.includes('node:')) return v8Name(l);
  const m = /^(?:async )?(\S+) \(/.exec(l);
  return m ? m[1] : '<anonymous>';
};
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main) /.test(l) || /node:internal\/(timers|process\/task_queues):/.test(l)) break;
    out.push(frameOf(l));
  }
  return out.join(' | ');
};
const dir = fs.mkdtempSync(path.join(require('os').tmpdir(), 'dcf-'));
const head = (e) => String(e && e.stack).split('\n')[0].replace(dir, '<dir>').replaceAll(path.sep, '/');
const show = (label, f) => {
  try {
    const v = f();
    print(label, 'no throw', typeof v);
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};
const here = function here() { return new Error('here'); };
const boom = function boom() { throw new Error('boom'); };
const tick = () => new Promise((resolve) => setImmediate(resolve));

process.on('uncaughtException', (e) => print('uncaught', head(e), '|', frames(e)));

(async function main() {
  const idle = dc.tracingChannel('idle');
  show('traceSync idle', () => idle.traceSync(boom, {}, null));
  show('traceSync idle no context', () => idle.traceSync(boom));
  show('tracePromise idle', () => idle.tracePromise(boom, {}, null));
  show('traceCallback idle', () => idle.traceCallback(boom, -1, {}, null, () => {}));
  show('traceSync idle fn', () => idle.traceSync(function fn() { print('fn |', frames(here())); }));
  show('traceSync idle not a function', () => idle.traceSync(1));
  show('tracePromise idle not a function', () => idle.tracePromise(null));

  const tc = dc.tracingChannel('busy');
  const handlers = {};
  for (const k of ['start', 'end', 'asyncStart', 'asyncEnd', 'error']) {
    handlers[k] = { [k]() { print(' ', k, '|', frames(here())); } }[k];
  }
  tc.subscribe(handlers);
  show('traceSync', () => tc.traceSync(function fn() { print('fn |', frames(here())); return 1; }, {}, null));
  show('traceSync throws', () => tc.traceSync(boom, {}, null));
  show('tracePromise', () => tc.tracePromise(async function fn() { print('fn |', frames(here())); return 1; }, {}, null));
  await tick();
  show('tracePromise rejects', () => tc.tracePromise(async function fn() { throw new Error('rejects'); }, {}, null).catch(() => {}));
  await tick();
  show('tracePromise throws', () => tc.tracePromise(boom, {}, null));
  show('tracePromise thenable', () => tc.tracePromise(function fn() { return { then(r) { r(1); } }; }, {}, null));
  await tick();
  show('traceCallback', () => tc.traceCallback(function fn(a, cb) {
    print('fn |', frames(here()));
    setImmediate(() => cb(null, a));
  }, -1, {}, null, 1, function cb(err, res) { print('cb |', frames(here())); }));
  await tick();
  show('traceCallback cb throws', () => tc.traceCallback(function fn(cb) { cb(new Error('e')); }, 0, {}, null, boom));
  show('traceCallback not a function', () => tc.traceCallback(function fn() {}, 0, {}, null, 1));
  show('traceCallback position', () => tc.traceCallback(function fn() {}, 5, {}, null, () => {}));
  show('traceCallback throws', () => tc.traceCallback(boom, -1, {}, null, () => {}));
  show('traceSync frozen context', () => tc.traceSync(() => 1, Object.freeze({}), null));
  show('traceSync not a function', () => tc.traceSync(1, {}, null));
  show('tracePromise frozen context', () => tc.tracePromise(async () => 1, Object.freeze({}), null)
    .catch((e) => print('tracePromise frozen context rejects', head(e), '|', frames(e))));
  await tick();
  show('tracePromise frozen context rejected', () => tc.tracePromise(async () => { throw new Error('r'); }, Object.freeze({}), null)
    .catch((e) => print('tracePromise frozen context rejected rejects', head(e), '|', frames(e))));
  await tick();
  show('traceCallback frozen context', () => tc.traceCallback(function fn(cb) { cb(null, 1); }, 0, Object.freeze({}), null, () => {}));
  show('TracingChannel subscribe handler', () => tc.subscribe({ start: 1 }));
  show('TracingChannel subscribe getter', () => tc.subscribe({ get start() { throw new Error('getter'); } }));
  show('TracingChannel unsubscribe getter', () => tc.unsubscribe({ get end() { throw new Error('getter'); } }));
  show('tracingChannel getter', () => dc.tracingChannel({ get start() { throw new Error('getter'); } }));
  tc.unsubscribe(handlers);

  show('channel number', () => dc.channel(1));
  show('subscribe number', () => dc.subscribe(1, () => {}));
  show('unsubscribe number', () => dc.unsubscribe(1, () => {}));
  show('subscribe not a function', () => dc.subscribe('c1', 1));
  show('subscribe active not a function', () => dc.channel('c1').subscribe(1));
  show('Channel subscribe not a function', () => dc.channel('c2').subscribe(null));
  show('tracingChannel number', () => dc.tracingChannel(1));
  show('tracingChannel null', () => dc.tracingChannel(null));
  show('tracingChannel object', () => dc.tracingChannel({ start: 1 }));
  show('tracingChannel channels', () => dc.tracingChannel({
    start: dc.channel('s'), end: dc.channel('e'), asyncStart: dc.channel('as'), asyncEnd: 'x', error: dc.channel('er'),
  }));
  show('TracingChannel subscribe null', () => dc.tracingChannel('n').subscribe(null));
  show('TracingChannel unsubscribe null', () => dc.tracingChannel('n').unsubscribe(null));

  const ch = dc.channel('pub');
  ch.subscribe(function sub(msg, name) { print('sub |', msg, String(name), '|', frames(here())); });
  show('publish', () => ch.publish(1));
  ch.subscribe(function bad() { throw new Error('subscriber'); });
  show('publish throws', () => ch.publish(2));
  await tick();
  show('dc.subscribe publish', () => {
    dc.subscribe('pub2', function sub2() { print('sub2 |', frames(here())); });
    dc.channel('pub2').publish(3);
  });

  show('runStores idle', () => dc.channel('rs-idle').runStores({}, boom, null));
  show('runStores idle fn', () => dc.channel('rs-idle').runStores({}, function fn() { print('fn |', frames(here())); }));
  const rs = dc.channel('rs');
  rs.subscribe(function sub() { print('sub |', frames(here())); });
  show('runStores', () => rs.runStores({}, function fn() { print('fn |', frames(here())); }, null));
  show('runStores throws', () => rs.runStores({}, boom, null));
  const store = { run(context, next) { print('store.run |', frames(here())); return next(); } };
  rs.bindStore(store, function transform(data) { print('transform |', frames(here())); return data; });
  show('runStores store', () => rs.runStores({}, function fn() { print('fn |', frames(here())); }, null));
  rs.bindStore(store, function transform() { throw new Error('transform'); });
  show('runStores transform throws', () => rs.runStores({}, function fn() { print('fn |', frames(here())); }, null));
  await tick();
  rs.unbindStore(store);
  const st = dc.channel('st');
  st.bindStore(store);
  show('bindStore no subscriber', () => st.runStores({}, function fn() { print('fn |', frames(here())); }, null));

  fs.writeFileSync(path.join(dir, 'body.js'), 'module.exports = new Error("body");\n');
  fs.writeFileSync(path.join(dir, 'throws.js'), 'throw new Error("throws");\n');
  fs.writeFileSync(path.join(dir, 'body2.js'), 'module.exports = new Error("body2");\n');
  fs.writeFileSync(path.join(dir, 'inner.js'), 'module.exports = require("./body2.js");\n');
  show('require body', () => { throw require(path.join(dir, 'body.js')); });
  show('require inner', () => { throw require(path.join(dir, 'inner.js')); });
  show('require throws', () => require(path.join(dir, 'throws.js')));
  show('require missing', () => require('./no-such-module-dcf'));
  show('require missing json', () => require(path.join(dir, 'nope.json')));
  fs.rmSync(dir, { recursive: true });
})();
