// The frames of a promise executor, which V8 calls from the Promise constructor's builtin frame: a
// trace taken in the executor shows "new Promise (<anonymous>)" between it and the function that
// made the promise, and the executor's own call is no [[Construct]]. Each case runs three rounds,
// so the constructor's machine-code path runs as well as its first construct in Go.
const out = [];
const frames = (s) => {
  if (s === undefined) return 'undefined';
  const fs = [];
  for (const l of String(s).split('\n').slice(1)) {
    const t = l.trim();
    if (t.startsWith('at driver ')) break;
    fs.push(t.replace(/ \(.*?(:\d+:\d+)?\)$/, (m, pos) => pos ? ' ' + pos.slice(1) : '').replace(/^at .*?:(\d+:\d+)$/, 'at $1'));
  }
  return fs.join(' < ');
};
const sites = (e) => {
  const prev = Error.prepareStackTrace;
  Error.prepareStackTrace = (err, cs) => cs.map((c) => `${c.getFunctionName()}/${c.isConstructor()}`);
  const s = e.stack;
  Error.prepareStackTrace = prev;
  const i = s.findIndex((x) => x.startsWith('driver/'));
  return s.slice(0, i < 0 ? s.length : i).join(' < ');
};
class P extends Promise {}
function thrower() { throw new Error('t'); }
function named() { let s; new Promise(function exec() { s = new Error('n').stack; }); return s; }
function arrow() { let s; new Promise(() => { s = new Error('a').stack; }); return s; }
function nested() { let s; new Promise(() => { try { thrower(); } catch (e) { s = e.stack; } }); return s; }
function sub() { let s; new P(function exec() { s = new Error('p').stack; }); return s; }
function capture() { const o = {}; new Promise(function exec() { Error.captureStackTrace(o); }); return o.stack; }
function captureExec() {
  const o = {};
  new Promise(function exec() { (function inner() { Error.captureStackTrace(o, exec); })(); });
  return o.stack;
}
function inner2() { let s; new Promise(() => { new Promise(function deeper() { s = new Error('d').stack; }); }); return s; }
function callSites() { let s; new Promise(function exec() { s = sites(new Error('c')); }); return s; }
function resolveIn() { let s; new Promise((resolve) => { resolve(1); s = new Error('r').stack; }); return s; }
function driver(f) { return f(); }
const cases = [named, arrow, nested, sub, capture, captureExec, inner2, callSites, resolveIn];
const rejected = [];
for (let round = 0; round < 3; round++) {
  for (const f of cases) {
    let s;
    try { s = driver(f); } catch (e) { s = 'THROW\n' + e.message; }
    out.push(f.name + ': ' + (f === callSites ? s : frames(s)));
  }
  rejected.push(driver(function rejects() { return new Promise(function exec() { thrower(); }); }));
  rejected.push(driver(function rejectsArrow() { return new Promise(() => { throw new Error('ra'); }); }));
}
for (const p of rejected) p.catch((e) => out.push('rejected: ' + frames(e.stack)));
Promise.allSettled(rejected).then(() => { if (typeof process === 'object') console.log(out.join('\n')); });
