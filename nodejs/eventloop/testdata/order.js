// The order Node runs callbacks in: the nextTick queue ahead of promise jobs at every checkpoint (the
// end of the main script, and after each timer, immediate and I/O callback), the phases of the loop
// (timers, then I/O, then immediates), and timers by expiry. Each case runs from the macrotask the
// previous one ended in; `next` is called from its last callback.
const fs = require('fs');
const cases = [];
function next() {
  const c = cases.shift();
  if (c) c();
}

// The main script's end is a checkpoint: ticks (and the ticks they queue) first, then every promise
// job; a tick queued by a promise job waits for the promise jobs queued before it.
Promise.resolve().then(() => print('main: promise 1'));
queueMicrotask(() => print('main: microtask 1'));
process.nextTick(() => print('main: tick 1'));
Promise.resolve().then(() => {
  print('main: promise 2');
  process.nextTick(() => print('main: tick from promise'));
  Promise.resolve().then(() => print('main: promise from promise'));
});
process.nextTick((a, b) => {
  print('main: tick 2', a, b);
  process.nextTick(() => print('main: tick from tick'));
  Promise.resolve().then(() => print('main: promise from tick'));
  queueMicrotask(() => print('main: microtask from tick'));
}, 'x', 'y');
queueMicrotask(() => {
  print('main: microtask 2');
  process.nextTick(() => print('main: tick from microtask'));
});
print('main: sync end');
setTimeout(next, 1);

// Timers due in the same phase each get their own checkpoint.
cases.push(() => {
  print('--- timers');
  setTimeout(() => {
    print('timer 1');
    process.nextTick(() => print('tick after timer 1'));
    Promise.resolve().then(() => print('promise after timer 1'));
  }, 1);
  setTimeout(() => {
    print('timer 2');
    Promise.resolve().then(() => {
      print('promise after timer 2');
      process.nextTick(() => print('tick from that promise'));
    });
  }, 1);
  setTimeout(() => { print('timer 3'); next(); }, 1);
});

// Inside an I/O callback the check phase comes before the next timers phase, so setImmediate
// runs before setTimeout(0), whatever the clock says.
cases.push(() => {
  print('--- io');
  fs.stat(__filename, () => {
    print('stat callback');
    setTimeout(() => { print('io: timeout'); next(); }, 0);
    setImmediate(() => print('io: immediate'));
    process.nextTick(() => print('io: tick'));
    Promise.resolve().then(() => print('io: promise'));
  });
});

// Immediates queued by an immediate run on the next turn; each gets its own checkpoint.
cases.push(() => {
  print('--- immediates');
  setImmediate(() => {
    print('immediate a');
    process.nextTick(() => print('tick after a'));
    Promise.resolve().then(() => print('promise after a'));
    setImmediate(() => { print('immediate c (queued by a)'); next(); });
  });
  setImmediate((x) => print('immediate b', x), 'arg');
  const cleared = setImmediate(() => print('cleared immediate ran'));
  clearImmediate(cleared);
});

// A timer callback's setImmediate runs before its setTimeout(0).
cases.push(() => {
  print('--- timeout schedules both');
  setTimeout(() => {
    setTimeout(() => { print('inner timeout'); next(); }, 0);
    setImmediate(() => print('inner immediate'));
  }, 0);
});

// Deep tick recursion finishes before any promise job, and promise jobs chained from a tick run
// in queue order.
cases.push(() => {
  print('--- deep ticks');
  setTimeout(() => {
    let n = 0;
    function again() {
      n++;
      if (n < 5) process.nextTick(again);
      else print('ticks done', n);
    }
    Promise.resolve().then(() => print('promise before ticks'));
    process.nextTick(again);
    Promise.resolve()
      .then(() => { print('chain 1'); process.nextTick(() => print('tick in chain')); })
      .then(() => print('chain 2'))
      .then(() => { print('chain 3'); next(); });
  }, 0);
});

// Expired timers run by expiry; a timer set inside a timer waits for the next turn even with delay
// 0 (Node makes it 1ms); clearTimeout from an earlier timer stops a later one due in the same phase.
cases.push(() => {
  print('--- expiry');
  setTimeout(() => {
    // The shorter delays first: each insert reads the loop time afresh, as node's getLibuvNow
    // does, so a later insert never expires before an earlier one of a shorter delay.
    let t;
    setTimeout(() => {
      print('delay 1');
      clearTimeout(t);
      setTimeout(() => { print('set during the phase'); next(); }, 0);
    }, 1);
    t = setTimeout(() => print('cleared timer ran'), 1);
    setTimeout(() => print('delay 1, second'), 1);
    setTimeout(() => print('delay 1.5'), 1.5);
    setTimeout(() => print('delay 2'), 2);
    setTimeout(() => print('delay 3'), 3);
    const start = Date.now();
    while (Date.now() - start < 10);
  }, 0);
});

// An interval repeats until cleared, with a checkpoint after each run; this is the handle's.
cases.push(() => {
  print('--- interval');
  let n = 0;
  const iv = setInterval(function (tag) {
    n++;
    print('interval', tag, n, this === iv);
    process.nextTick(() => print('tick after interval', n));
    if (n === 3) {
      clearInterval(iv);
      setTimeout(next, 5);
    }
  }, 1, 'tag');
});

// A promise resolved from an fs callback, awaited: the await resumes at that callback's checkpoint.
cases.push(() => {
  print('--- await io');
  (async () => {
    const st = await new Promise((res) => fs.stat(__filename, (err, s) => {
      print('stat done');
      process.nextTick(() => print('tick before resume'));
      res(s);
    }));
    print('resumed', st.isFile());
    setImmediate(next);
  })();
});

cases.push(() => print('--- end'));
