// internal/freelist's FreeList, which _http_common's parser pool is made from: the class, a list's
// fields and util.inspect, alloc and free, the reads and calls they make in node's order, and the
// frames of their errors and of the calls they make, the server's and client's pool use included.
const http = require('http');
const util = require('util');
const common = require('_http_common');
const { parsers } = common;
const FreeList = parsers.constructor;

const where = (l) => l.trim().replace(/^at /, '');
const frames = (stack) => stack.split('\n').slice(1).map(where)
  .filter((l) => /node:internal\/freelist|node:_http|node:http|Reflect|^(new )?(\w+\.)?u_/.test(l))
  .map((l) => /node:|<anonymous>/.test(l) ? l : l.replace(/ \(.*\)$/, ''))
  .join(' | ');
const err = (label, f) => {
  try {
    print(label, 'ok', util.inspect(f()));
  } catch (e) {
    print(label, e.name, e.message, '|', frames(e.stack));
  }
};

print(FreeList.name, FreeList.length, typeof FreeList, Object.getOwnPropertyNames(FreeList).join(),
  Object.getOwnPropertyNames(FreeList.prototype).join(), FreeList.prototype.constructor === FreeList);
for (const k of ['alloc', 'free']) {
  const d = Object.getOwnPropertyDescriptor(FreeList.prototype, k);
  print(k, d.value.name, d.value.length, d.writable, d.enumerable, d.configurable, typeof d.value.prototype);
}
err('call', () => FreeList('a', 1, Object));
err('new alloc', () => new FreeList.prototype.alloc());
print(util.inspect(parsers), Object.keys(parsers).join(), parsers.ctor.name, parsers instanceof FreeList);
print(util.inspect(new FreeList()), util.inspect(new FreeList('n', 3, null, 'extra')));

let self;
const fl = new FreeList('test', 2, function u_ctor(...args) {
  self = this;
  return { made: args.join('+') };
});
print(util.inspect(fl), Object.keys(fl).join());
const a = fl.alloc(1, 2);
print('alloc ctor', a.made, self === fl);
print('free', fl.free('x'), fl.free('y'), fl.free('z'), fl.list.join());
print('alloc pooled', fl.alloc(), fl.alloc(), fl.list.length, fl.alloc('q').made);
print(util.inspect(fl));

class u_Sub extends FreeList {
  set name(v) {
    print('sub set name', v, frames(new Error().stack));
  }
}
const sub = new u_Sub('s', 1, Object);
print('sub', util.inspect(sub), Object.keys(sub).join(), sub instanceof FreeList);

err('alloc null', () => FreeList.prototype.alloc.call(null));
err('alloc undefined', () => FreeList.prototype.alloc.call(undefined));
err('alloc number', () => FreeList.prototype.alloc.call(5));
err('alloc no list', () => FreeList.prototype.alloc.call({}));
err('alloc pop not fn', () => FreeList.prototype.alloc.call({ list: { length: 1 } }));
err('alloc pop throws', () => FreeList.prototype.alloc.call({
  list: { length: 1, pop: function u_pop() { throw new Error('pop'); } },
}));
err('alloc ctor number', () => new FreeList('x', 1, 5).alloc());
err('alloc ctor class', () => new FreeList('x', 1, class u_K {}).alloc());
err('alloc ctor throws', () => new FreeList('x', 1, function u_throw() { throw new Error('boom'); }).alloc(7));
err('free null', () => FreeList.prototype.free.call(null, 1));
err('free no list', () => FreeList.prototype.free.call({ max: 1 }, 1));
err('free push not fn', () => FreeList.prototype.free.call({ list: { length: 0 }, max: 1 }, 1));
err('free push throws', () => FreeList.prototype.free.call({
  list: { length: 0, push: function u_push() { throw new Error('push'); } }, max: 1,
}, 1));
err('free full', () => FreeList.prototype.free.call({ list: { length: 3 }, max: 3 }, 1));
err('free strings', () => FreeList.prototype.free.call({ list: { length: '10', push() {} }, max: '9' }, 1));

const log = [];
const spy = (label) => ({
  get list() {
    log.push(`${label} list ${frames(new Error().stack)}`);
    return this._l;
  },
  get max() {
    log.push(`${label} max ${frames(new Error().stack)}`);
    return 5;
  },
  get ctor() {
    log.push(`${label} ctor ${frames(new Error().stack)}`);
    return function u_made() { return 'made'; };
  },
});
const s1 = spy('alloc');
s1._l = { length: { valueOf() { log.push(`alloc valueOf ${frames(new Error().stack)}`); return 1; } },
  pop() { log.push(`alloc pop ${frames(new Error().stack)}`); return 'popped'; } };
print('spy alloc', FreeList.prototype.alloc.call(s1));
const s2 = spy('alloc empty');
s2._l = [];
print('spy alloc empty', FreeList.prototype.alloc.call(s2));
const s3 = spy('free');
s3._l = { length: { valueOf() { log.push(`free valueOf ${frames(new Error().stack)}`); return 1; } },
  push(v) { log.push(`free push ${v} ${frames(new Error().stack)}`); } };
print('spy free', FreeList.prototype.free.call(s3, 'v'));
for (const l of log) print(l);

const pool = [];
const ctor = parsers.ctor;
parsers.list.length = 0;
parsers.ctor = function u_pool(...args) {
  pool.push(`ctor ${args.length} ${frames(new Error().stack)}`);
  return ctor.apply(this, args);
};
const list = parsers.list;
parsers.list = Object.assign([], {
  push(p) {
    pool.push(`push ${frames(new Error().stack)}`);
    return Array.prototype.push.call(this, p);
  },
});
const server = http.createServer((req, res) => res.end('ok'));
server.listen(0, () => {
  http.get({ port: server.address().port, agent: false }, (res) => {
    res.resume();
    res.on('end', () => {
      server.close(() => {
        setImmediate(() => {
          parsers.ctor = ctor;
          parsers.list = list;
          for (const l of pool.sort()) print('pool', l);
        });
      });
    });
  });
});
