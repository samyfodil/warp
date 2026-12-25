'use strict';
// The frames of node's console functions in a stack taken under them: a stream's write under
// kWriteToConsole ("value") under each method, a custom inspect under the format, a diagnostics
// channel's subscriber under publish, a getter of the inspect options, the 'error' listener check
// of a write and of a failed write's handler, a warning's stack, and console.trace's cut. Only the
// console's frames and the case's own are printed, the case's up to its call into the console.
const { Console } = require('console');
const { Writable } = require('stream');
const dc = require('diagnostics_channel');
const util = require('util');

const frames = (stack) => {
  const out = [];
  for (const l of stack.split('\n').slice(1).map((s) => s.trim())) {
    if (l.includes('node:internal/console/')) {
      out.push(l);
    } else if (out.length && l.includes(__filename)) {
      out.push(l.replace(__filename, '<file>'));
      break;
    }
  }
  return out.join(' | ');
};
let label = '';
const take = () => print(label, frames(new Error().stack));
const w = new Writable({ write(c, e, cb) { if (label) take(); cb(); } });
const c = new Console(w);
const run = (l, fn) => { label = l; fn(); label = ''; };

run('log', () => c.log('x'));
run('info', () => c.info('x'));
run('debug', () => c.debug('x'));
run('warn', () => c.warn('x'));
run('error', () => c.error('x'));
run('dir', () => c.dir({}));
run('count', () => c.count('a'));
run('assert', () => c.assert(false, 'm'));
run('group', () => c.group('g'));
c.groupEnd();
run('custom inspect', () => c.log({ [util.inspect.custom]() { take(); return 'o'; } }));
run('toString in a format', () => c.log('%s', { toString() { take(); return 's'; } }));
const sub = () => take();
dc.subscribe('console.warn', sub);
run('subscriber', () => c.warn('x'));
dc.unsubscribe('console.warn', sub);
let getting = false;
const withGetter = new Console({ stdout: w, inspectOptions: { get colors() { if (getting) take(); return false; } } });
run('inspect options getter', () => { getting = true; withGetter.log({ a: 1 }); getting = false; });
const counted = new Writable({ write(chunk, e, cb) { cb(); } });
counted.listenerCount = function(...a) { if (label) take(); return Writable.prototype.listenerCount.apply(this, a); };
run('listener check', () => new Console(counted).log('x'));

// A failed write's handler checks for a listener after the write, in a tick of its own.
const failing = new Writable({ write(chunk, e, cb) { cb(new Error('w')); } });
failing.on('error', () => {});
failing.listenerCount = function(...a) { if (label) take(); return Writable.prototype.listenerCount.apply(this, a); };
label = 'failed write';
new Console(failing).log('x');

process.nextTick(() => {
  label = '';
  process.once('warning', (warning) => print('warning', frames(warning.stack)));
  c.countReset('nope');
  const traced = new Writable({ write(chunk, e, cb) {
    const ls = String(chunk).split('\n');
    print('trace', ls[0], '|', ls[1].trim().replace(__filename, '<file>'));
    cb();
  } });
  new Console(traced).trace('t');
  // The global console's methods are bound to it; its toStringTag names their receiver.
  Object.defineProperty(console, '_stdout', { value: w, configurable: true, writable: true });
  label = 'global log';
  console.log('g');
  label = '';
});
