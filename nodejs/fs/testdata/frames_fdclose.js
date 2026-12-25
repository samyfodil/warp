// An async trace through fs.promises' readFile and writeFile of a path goes on past the last await
// of the function that failed (readFileHandle, writeFileHandle's write, fsCall's fsync) to what
// awaits readFile or writeFile, as V8 follows handleFdClose's then into their promise. Linux only:
// it fails a write on /dev/full and an fsync on /dev/null.
const fsp = require('fs/promises');

const frames = (e) => String(e.stack).split('\n').slice(1).map((l) => l.trim().replace(/^at /, ''))
  .map((l) => (l.includes('node:') ? l : l.replace(/ \(.*\)$/, '').replace(/ \S*frames_fdclose\.js.*$/, '')))
  .join(' | ');

async function user(label, f) {
  try {
    await f();
    print(label, 'ok');
  } catch (e) {
    print(label, e.code, '|', frames(e));
  }
}

(async () => {
  await user('readFile dir', () => fsp.readFile(TMP));
  await user('readFile dir utf8', () => fsp.readFile(TMP, 'utf8'));
  await user('writeFile full', () => fsp.writeFile('/dev/full', 'x'));
  await user('writeFile full buffer', () => fsp.writeFile('/dev/full', Buffer.from('x')));
  await user('writeFile flush', () => fsp.writeFile('/dev/null', 'x', { flush: true }));
  await user('writeFile flush buffer', () => fsp.writeFile('/dev/null', Buffer.from('x'), { flush: true }));
})();
