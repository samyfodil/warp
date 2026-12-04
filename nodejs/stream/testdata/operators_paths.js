// The operators' timing and their other paths: the ticks each chunk takes through map, filter,
// flatMap, take and drop against a chain of reactions, map's concurrency and highWaterMark, thenables
// and rejections from the function, a throwing function, the signal before and during a run, an
// early end that closes the source, operators over a plain async iterable, flatMap of strings, sync
// and async iterables and of a non-iterable, the promise operators' early exits, reduce's signal and
// errors, and the argument errors.
const { Readable, PassThrough, Writable } = require('stream');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

function ticks(label, n) {
  let p = Promise.resolve();
  for (let i = 1; i <= n; i++) {
    p = p.then(() => print(label, 't' + i));
  }
}

// after is a promise that settles n reactions later, so that the cases do not race timers.
function after(n) {
  let p = Promise.resolve();
  for (let i = 0; i < n; i++) p = p.then();
  return p;
}

function codeOf(fn) {
  try {
    fn();
    return 'no throw';
  } catch (err) {
    return `${err.name} ${err.code}`;
  }
}

function collect(stream, label, done) {
  const got = [];
  stream.on('data', (c) => { got.push(c); print(label, 'data', c); });
  stream.on('error', (e) => print(label, 'error', e.name, e.code, e.message));
  stream.on('end', () => print(label, 'end', got.join(',')));
  stream.on('close', () => { print(label, 'close'); done(); });
}

task('map ticks', (done) => {
  collect(Readable.from([1, 2, 3]).map((x) => x * 2), 'map', done);
  ticks('map', 12);
});

task('filter ticks', (done) => {
  collect(Readable.from([1, 2, 3, 4]).filter((x) => x % 2 === 0), 'filter', done);
  ticks('filter', 16);
});

task('drop take ticks', (done) => {
  collect(Readable.from([1, 2, 3, 4, 5]).drop(1).take(2), 'droptake', done);
  ticks('droptake', 14);
});

task('flatMap ticks', (done) => {
  collect(Readable.from([1, 2]).flatMap((x) => [x, x * 10]), 'flat', done);
  ticks('flat', 14);
});

task('map concurrency and highWaterMark', (done) => {
  const started = [];
  const s = Readable.from([1, 2, 3, 4, 5, 6]).map(async (x) => {
    started.push(x);
    print('cc start', x, started.length);
    await after(x % 2 ? 9 : 2);
    print('cc end', x);
    return x;
  }, { concurrency: 2, highWaterMark: 1 });
  collect(s, 'cc', done);
});

task('map thenable and rejection', (done) => {
  const s = Readable.from([1, 2, 3]).map((x) => {
    if (x === 1) return { then(ok) { print('then called'); ok('thenable'); } };
    if (x === 2) return Promise.resolve('native');
    return Promise.reject(new Error('rejected ' + x));
  });
  collect(s, 'then', done);
  ticks('then', 10);
});

task('map throws', (done) => {
  const src = Readable.from([1, 2, 3]);
  const s = src.map((x) => {
    if (x === 2) throw new Error('fn threw');
    return x;
  });
  collect(s, 'throws', () => {
    print('throws src destroyed', src.destroyed);
    done();
  });
});

task('signal aborted before', (done) => {
  const ac = new AbortController();
  ac.abort();
  collect(Readable.from([1, 2]).map((x) => x, { signal: ac.signal }), 'pre', () => {
    collect(Readable.from([1, 2]).drop(0, { signal: ac.signal }), 'predrop', () => {
      collect(Readable.from([1, 2]).take(1, { signal: ac.signal }), 'pretake', done);
    });
  });
});

task('signal during map', (done) => {
  const ac = new AbortController();
  let n = 0;
  const s = Readable.from([1, 2, 3, 4]).map(async (x, { signal }) => {
    if (++n === 2) {
      ac.abort();
      print('inner signal aborted', signal.aborted);
    }
    return x;
  }, { signal: ac.signal });
  collect(s, 'during', done);
});

task('early end closes the source', (done) => {
  let closed = false;
  const src = Readable.from((function* () {
    try {
      for (let i = 1; ; i++) yield i;
    } finally {
      closed = true;
      print('source finally');
    }
  })());
  const s = src.map((x) => x + 100).take(2);
  collect(s, 'early', () => {
    setImmediate(() => {
      print('early source closed', closed, src.destroyed);
      done();
    });
  });
});

task('destroy the result', (done) => {
  const src = new Readable({ read() {} });
  src.push('a');
  const s = src.map((x) => String(x).toUpperCase());
  s.on('data', (c) => {
    print('destroy data', c);
    s.destroy();
  });
  s.on('close', () => {
    setImmediate(() => {
      print('destroy src', src.destroyed);
      done();
    });
  });
});

task('plain async iterable', async (done) => {
  const it = {
    async *[Symbol.asyncIterator]() {
      yield 'p';
      yield 'q';
    },
  };
  print('plain toArray', (await Readable.prototype.toArray.call(it)).join(','));
  print('plain reduce', await Readable.prototype.reduce.call(it, (a, b) => a + b, '>'));
  collect(Readable.prototype.map.call(it, (x) => x + x), 'plainmap', done);
});

task('flatMap kinds', (done) => {
  const s = Readable.from([0, 1, 2, 3]).flatMap((x) => {
    switch (x) {
      case 0: return 'ab';
      case 1: return (async function* () { yield 'g1'; yield 'g2'; })();
      case 2: return new Set(['s1']);
      default: return 7;
    }
  });
  collect(s, 'kinds', done);
});

task('some every find forEach exits', async (done) => {
  const mk = () => {
    const src = Readable.from((function* () {
      try {
        for (let i = 1; i <= 6; i++) { print('pull', i); yield i; }
      } finally {
        print('gen finally');
      }
    })());
    return src;
  };
  let s = mk();
  print('some', await s.some((x) => x === 2), s.destroyed);
  s = mk();
  print('every', await s.every(async (x) => x < 3), s.destroyed);
  s = mk();
  print('find', await s.find((x) => x > 1), s.destroyed);
  const order = [];
  await Readable.from([3, 1, 2]).forEach(async (x) => {
    await after(x * 4);
    order.push(x);
  }, { concurrency: 3 });
  print('forEach order', order.join(','));
  try {
    await Readable.from([1, 2]).forEach(() => { throw new Error('each threw'); });
  } catch (err) {
    print('forEach threw', err.message);
  }
  done();
});

task('reduce paths', async (done) => {
  const ac = new AbortController();
  ac.abort('why');
  const src = Readable.from([1, 2]);
  try {
    await src.reduce((a, b) => a + b, 0, { signal: ac.signal });
  } catch (err) {
    print('reduce pre', err.name, err.cause, src.destroyed);
  }
  let inner;
  const ac2 = new AbortController();
  try {
    await Readable.from([1, 2, 3]).reduce(async (a, b, { signal }) => {
      inner = signal;
      if (b === 3) ac2.abort();
      return a + b;
    }, 0, { signal: ac2.signal });
    print('reduce during resolved');
  } catch (err) {
    print('reduce during', err.name, inner.aborted);
  }
  try {
    await Readable.from([1, 2]).reduce(() => { throw new Error('reducer threw'); });
  } catch (err) {
    print('reduce threw', err.message, inner.aborted);
  }
  print('reduce one', await Readable.from([9]).reduce((a, b) => a + b));
  print('reduce initial only', await Readable.from([]).reduce((a, b) => a + b, 'init'));
  try {
    await Readable.from([]).reduce((a, b) => a + b);
  } catch (err) {
    print('reduce empty', err.name, err.code, err.message);
  }
  done();
});

task('toArray paths', async (done) => {
  const ac = new AbortController();
  ac.abort('stop');
  try {
    await Readable.from([1]).toArray({ signal: ac.signal });
    print('toArray pre-aborted resolved');
  } catch (err) {
    print('toArray pre', err.name, err.cause);
  }
  const src = new Readable({ read() {} });
  src.push('x');
  setTimeout(() => src.destroy(new Error('src broke')), 2);
  try {
    await src.toArray();
  } catch (err) {
    print('toArray src error', err.message);
  }
  done();
});

task('compose operator', async (done) => {
  const t = new PassThrough();
  const out = await Readable.from(['c1', 'c2']).compose(t).toArray();
  print('compose', out.map(String).join(','));
  const ended = new Writable({ write(c, e, cb) { cb(); } });
  ended.end();
  print('compose ended', codeOf(() => Readable.from(['x']).compose(new Readable({ read() {} }))));
  done();
});

task('bigint and symbol counts', async (done) => {
  print('take 2n', (await Readable.from([1, 2, 3]).take(2n).toArray()).join(','));
  print('drop 1n', (await Readable.from([1, 2, 3]).drop(1n).toArray()).join(','));
  print('take symbol', codeOf(() => Readable.from([1]).take(Symbol('s'))));
  done();
});

task('argument errors', (done) => {
  const r = () => Readable.from([1]);
  print('map fn', codeOf(() => r().map(null)));
  print('map options', codeOf(() => r().map((x) => x, 5)));
  print('map signal', codeOf(() => r().map((x) => x, { signal: {} })));
  print('map concurrency 0', codeOf(() => r().map((x) => x, { concurrency: 0 })));
  print('map concurrency float', codeOf(() => r().map((x) => x, { concurrency: 2.7 })));
  print('map concurrency str', codeOf(() => r().map((x) => x, { concurrency: '3' })));
  print('map hwm -1', codeOf(() => r().map((x) => x, { highWaterMark: -1 })));
  print('filter fn', codeOf(() => r().filter(1)));
  print('flatMap fn', codeOf(() => r().flatMap(1)));
  print('drop nan', codeOf(() => r().drop('x')));
  print('drop neg', codeOf(() => r().drop(-1)));
  print('take options', codeOf(() => r().take(1, null)));
  print('take options str', codeOf(() => r().take(1, 's')));
  print('new map', codeOf(() => new (r().map)((x) => x)));
  Promise.allSettled([
    r().toArray(5),
    r().forEach(5),
    r().some('x'),
    r().every(null),
    r().find(),
    r().reduce((a) => a, 0, { signal: 1 }),
  ]).then((res) => {
    for (const x of res) print('promise op', x.status, x.reason?.code);
    done();
  });
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
