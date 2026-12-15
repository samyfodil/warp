// readFile, writeFile and appendFile check their arguments in node's orders, which differ by form:
// readFileSync and writeFileSync of a UTF-8 string are node's C++ fast paths (an int32 is an fd as
// it stands, the flags and mode always checked); the others validate an fd and skip the flags and
// mode an open would check, and fs.open parses the mode before the flags where openSync parses it
// after. An AbortSignal is validated by getOptions and ignored by the sync forms; the callback forms
// hand an AbortError to the callback at once when it is aborted already, and readFile and writeFile
// check it again after their open (a write aborted meanwhile leaves the file opened and empty).
// (Left out: node 23's readFile of an fd drops every failure after its fstat, an abort's too, and
// fails one that is not open with a TypeError of its own.)
const fs = require('fs');
const path = require('path');
const f = path.join(TMP, 'rw');
const g = path.join(TMP, 'rw2');
const h = path.join(TMP, 'rw3');
fs.writeFileSync(f, 'hello');
const show = (e) => e ? `${e.name}${e.code ? ' ' + e.code : ''}${e.syscall ? ' ' + e.syscall : ''}: ` +
  `${e.message.split(TMP).join('<tmp>')}${e.cause !== undefined ? ` (cause ${String(e.cause)})` : ''}` : 'ok';
const run = (label, fn) => {
  let r;
  try {
    r = fn();
    r = r === undefined ? 'ok' : JSON.stringify(String(r));
  } catch (e) {
    r = show(e);
  }
  print(`${label}: ${r}`);
};
const fd = fs.openSync(f, 'r+');
const bad = 99;
const aborted = AbortSignal.abort('why');

run('readFileSync bad path, bad flag', () => fs.readFileSync(true, { flag: 'bogus' }));
run('readFileSync utf8 bad path, bad flag', () => fs.readFileSync(true, { encoding: 'utf8', flag: 'bogus' }));
run('readFileSync bad flag', () => fs.readFileSync(f, { flag: 'bogus' }));
run('readFileSync flag 1.5', () => fs.readFileSync(f, { flag: 1.5 }));
run('readFileSync utf8 flag 2**31', () => fs.readFileSync(f, { encoding: 'utf8', flag: 2 ** 31 }));
run('readFileSync flag O_RDONLY', () => fs.readFileSync(f, { encoding: 'utf8', flag: fs.constants.O_RDONLY }));
run('readFileSync fd, bad flag', () => fs.readFileSync(fd, { flag: 'bogus' }));
run('readFileSync utf8 fd, bad flag', () => fs.readFileSync(fd, { encoding: 'utf8', flag: 'bogus' }));
run('readFileSync bad fd', () => fs.readFileSync(bad));
run('readFileSync utf8 bad fd', () => fs.readFileSync(bad, 'utf8'));
run('readFileSync aborted', () => fs.readFileSync(f, { signal: aborted }).length);
run('readFileSync signal 1', () => fs.readFileSync(f, { signal: 1 }));
run('readFileSync signal null', () => fs.readFileSync(f, { signal: null }));
run('readFileSync signal {aborted}', () => fs.readFileSync(f, { signal: { aborted: true } }).length);

run('writeFileSync bad path, bad flag, bad mode', () => fs.writeFileSync(true, 'x', { flag: 'bogus', mode: 'bad' }));
run('writeFileSync bad flag, bad mode', () => fs.writeFileSync(f, 'x', { flag: 'bogus', mode: 'bad' }));
run('writeFileSync buffer bad flag, bad mode', () => fs.writeFileSync(f, Buffer.from('x'), { flag: 'bogus', mode: 'bad' }));
run('writeFileSync buffer bad path, bad flag', () => fs.writeFileSync(true, Buffer.from('x'), { flag: 'bogus' }));
run('writeFileSync -1, bad flag', () => fs.writeFileSync(-1, 'x', { flag: 'bogus' }));
run('writeFileSync buffer -1, bad flag', () => fs.writeFileSync(-1, Buffer.from('x'), { flag: 'bogus' }));
run('writeFileSync latin1 -1', () => fs.writeFileSync(-1, 'x', 'latin1'));
run('writeFileSync bad fd', () => fs.writeFileSync(bad, 'x'));
run('writeFileSync buffer bad fd', () => fs.writeFileSync(bad, Buffer.from('x')));
run('writeFileSync bad data, bad path', () => fs.writeFileSync(true, 1));
run('writeFileSync flush yes, bad flag', () => fs.writeFileSync(f, 'x', { flush: 'yes', flag: 'bogus' }));
run('writeFileSync aborted', () => fs.writeFileSync(g, 'sync', { signal: aborted }));
run('writeFileSync flush', () => fs.writeFileSync(f, 'flushed', { flush: true }));
run('writeFileSync buffer flush', () => fs.writeFileSync(f, Buffer.from('flushed2'), { flush: true }));
run('writeFileSync flush null', () => fs.writeFileSync(f, 'flushed3', { flush: null }));
run('read back', () => fs.readFileSync(f, 'utf8'));
run('writeFileSync buffer fd, bad flag, bad mode', () => fs.writeFileSync(fd, Buffer.from('<fd>'), { flag: 'bogus', mode: 'bad' }));
run('appendFileSync fd, bad flag', () => fs.appendFileSync(fd, '<append>', { flag: 'bogus' }));
run('read back', () => fs.readFileSync(f, 'utf8'));

const step = (label, start) => new Promise((resolve) => {
  let sync = true;
  try {
    start((e, d) => {
      print(`${label}: ${show(e)}${d !== undefined ? ' ' + JSON.stringify(String(d)) : ''}${sync ? ' (at once)' : ''}`);
      resolve();
    });
  } catch (e) {
    print(`${label}: throws ${show(e)}`);
    resolve();
  }
  sync = false;
});

(async () => {
  await step('readFile bad path, bad flag', (cb) => fs.readFile(true, { flag: 'bogus' }, cb));
  await step('readFile bad flag', (cb) => fs.readFile(f, { flag: 'bogus' }, cb));
  await step('readFile', (cb) => fs.readFile(f, 'utf8', cb));
  await step('readFile aborted', (cb) => fs.readFile(f, { signal: aborted }, cb));
  await step('readFile aborted, bad flag', (cb) => fs.readFile(f, { signal: aborted, flag: 'bogus' }, cb));
  await step('readFile aborted, bad path', (cb) => fs.readFile(true, { signal: aborted }, cb));
  await step('readFile signal 1', (cb) => fs.readFile(f, { signal: 1 }, cb));
  await step('readFile signal {aborted}', (cb) => fs.readFile(f, { signal: { aborted: true } }, cb));
  await step('readFile abort after', (cb) => {
    const c = new AbortController();
    fs.readFile(f, { signal: c.signal }, cb);
    c.abort();
  });
  await step('readFile missing, abort after', (cb) => {
    const c = new AbortController();
    fs.readFile(path.join(TMP, 'none'), { signal: c.signal }, cb);
    c.abort();
  });
  await step('readFile flag 1.5', (cb) => fs.readFile(f, { flag: 1.5 }, cb));
  const rfd = fs.openSync(f, 'r');
  await step('readFile fd under a signal', (cb) => fs.readFile(rfd, { encoding: 'utf8', signal: new AbortController().signal }, cb));
  await step('readFile fd at its end', (cb) => fs.readFile(rfd, 'utf8', cb));
  fs.closeSync(rfd);
  const rfd2 = fs.openSync(f, 'r');
  await step('readFile fd, bad flag', (cb) => fs.readFile(rfd2, { encoding: 'utf8', flag: 'bogus' }, cb));
  fs.closeSync(rfd2);

  await step('writeFile bad path, bad flag, bad mode', (cb) => fs.writeFile(true, 'x', { flag: 'bogus', mode: 'bad' }, cb));
  await step('writeFile bad flag, bad mode', (cb) => fs.writeFile(f, 'x', { flag: 'bogus', mode: 'bad' }, cb));
  await step('writeFile bad flag', (cb) => fs.writeFile(f, 'x', { flag: 'bogus' }, cb));
  await step('writeFile bad data, bad path', (cb) => fs.writeFile(true, 1, cb));
  await step('writeFile flush yes, bad data', (cb) => fs.writeFile(f, 1, { flush: 'yes' }, cb));
  await step('writeFile -1', (cb) => fs.writeFile(-1, 'x', cb));
  await step('writeFile -1 aborted', (cb) => fs.writeFile(-1, 'x', { signal: aborted }, cb));
  await step('writeFile bad fd', (cb) => fs.writeFile(bad, 'x', cb));
  await step('writeFile aborted, bad path', (cb) => fs.writeFile(true, 'x', { signal: aborted }, cb));
  await step('writeFile aborted, bad flag', (cb) => fs.writeFile(h, 'x', { signal: aborted, flag: 'bogus' }, cb));
  print('exists after aborted: ' + fs.existsSync(h));
  await step('writeFile flag 1.5', (cb) => fs.writeFile(h, 'x', { flag: 1.5 }, cb));
  await step('writeFile abort after', (cb) => {
    const c = new AbortController();
    fs.writeFile(g, 'data', { signal: c.signal }, cb);
    c.abort('later');
  });
  print('after abort: ' + JSON.stringify(fs.readFileSync(g, 'utf8')));
  await step('writeFile under a signal', (cb) => fs.writeFile(g, 'data', { signal: new AbortController().signal }, cb));
  print('under a signal: ' + JSON.stringify(fs.readFileSync(g, 'utf8')));
  await step('writeFile under a signal, flush', (cb) => fs.writeFile(g, Buffer.from('more'), { signal: new AbortController().signal, flush: true, flag: 'a' }, cb));
  print('flushed: ' + JSON.stringify(fs.readFileSync(g, 'utf8')));
  await step('writeFile under a signal, missing dir', (cb) => fs.writeFile(path.join(TMP, 'no', 'x'), 'x', { signal: new AbortController().signal }, cb));
  await step('writeFile under a signal, bad mode', (cb) => fs.writeFile(g, 'x', { signal: new AbortController().signal, mode: 'bad' }, cb));
  await step('writeFile fd, bad flag, bad mode', (cb) => fs.writeFile(fd, '<wfd>', { flag: 'bogus', mode: 'bad' }, cb));
  await step('writeFile fd aborted', (cb) => fs.writeFile(fd, '<no>', { signal: aborted }, cb));
  await step('appendFile fd, bad flag', (cb) => fs.appendFile(fd, '<afd>', { flag: 'bogus' }, cb));
  await step('appendFile aborted', (cb) => fs.appendFile(f, 'z', { signal: aborted }, cb));
  await step('appendFile flush yes', (cb) => fs.appendFile(f, 'z', { flush: 'yes' }, cb));
  fs.closeSync(fd);
  print('final: ' + JSON.stringify(fs.readFileSync(f, 'utf8')));
})();
