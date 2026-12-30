// Stats.birthtime is when the file was created (statx's btime on Linux), not its ctime: a chmod
// moves ctime and leaves birthtime where it was. The same through stat, lstat, fstat, bigint
// Stats and the callback API. (TMP is on a file system that records birth times, ext4 here.) The
// chmod makes the file read-only, a change on Windows too, where a chmod that leaves the attributes
// as they were moves nothing.
const fs = require('fs');
const path = require('path');
const f = path.join(TMP, 'born');
fs.writeFileSync(f, 'x');
const b1 = fs.statSync(f);
const start = Date.now();
while (Date.now() - start < 30);
fs.chmodSync(f, 0o400);
const b2 = fs.statSync(f);
print('birthtime kept', b2.birthtimeMs === b1.birthtimeMs, b2.birthtime.getTime() === b1.birthtime.getTime());
print('ctime moved', b2.ctimeMs > b1.ctimeMs);
print('birthtime is not ctime', b2.birthtimeMs !== b2.ctimeMs);
print('birthtime before mtime', b2.birthtimeMs <= b2.mtimeMs, b2.birthtimeMs > 0);
const fd = fs.openSync(f, 'r');
print('fstat', fs.fstatSync(fd).birthtimeMs === b1.birthtimeMs);
fs.closeSync(fd);
print('lstat', fs.lstatSync(f).birthtimeMs === b1.birthtimeMs);
const big = fs.statSync(f, { bigint: true });
// birthtimeMs as a number rounds sec*1e3 + nsec/1e6 to a double, which can land on the next
// millisecond: the bigint one truncates.
print('bigint', Math.abs(Number(big.birthtimeNs) / 1e6 - b1.birthtimeMs) < 0.001, big.birthtimeNs / 1000000n === big.birthtimeMs);
fs.stat(f, (err, st) => {
  print('callback', err, st.birthtimeMs === b1.birthtimeMs);
  fs.chmodSync(f, 0o600);
});
