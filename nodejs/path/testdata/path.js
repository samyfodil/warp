// path edge cases, posix and win32. Every result is printed; testdata/path.node.txt is node's output.
// Results that depend on the working directory print it as <cwd>, and its parent and grandparent
// (which '..' reaches) as <cwd-1> and <cwd-2>.
const path = require('path');
// On Windows a result shows them as the native path (a drive, backslashes) or as posix's (no drive,
// slashes), which path.posix resolves against.
const cwd = process.cwd();
// path.win32 resolves a path relative to a drive against the directory the environment remembers
// for it (=C: and the like, which a shell sets) when there is one; the case leaves none.
for (const d of 'ABCDEFGHIJKLMNOPQRSTUVWXYZ') delete process.env[`=${d}:`];
const native = process.platform === 'win32' ? path.win32 : path.posix;
const dirs = [cwd, native.dirname(cwd), native.dirname(native.dirname(cwd))].filter((d) => d !== native.parse(d).root);
const posixOf = (d) => process.platform === 'win32' ? d.replace(/\\/g, '/').replace(/^[A-Za-z]:/, '') : d;
const quoted = (d) => JSON.stringify(d).slice(1, -1);
function show(v) {
  let s = JSON.stringify(v);
  if (typeof s === 'string') {
    dirs.forEach((d, i) => {
      const token = i === 0 ? '<cwd>' : `<cwd-${i}>`;
      const p = posixOf(d);
      s = s.split(quoted(d)).join(token).split(quoted(p.replace(/\//g, '\\'))).join(token).split(p).join(token);
    });
  }
  return s;
}
// A result that arguments naming no drive reach through the working directory's drive (resolve('/')
// on Windows, say) prints that drive as <drive>.
const drive = process.platform === 'win32' ? /^[A-Za-z]:/.exec(cwd)?.[0] : undefined;
const namesDrive = (args) => /[A-Za-z]:/.test(JSON.stringify(args));
function call(ns, name, args) {
  let r;
  try {
    r = show(path[ns][name](...args));
    if (drive && typeof r === 'string' && !namesDrive(args)) r = r.split(drive).join('<drive>');
  } catch (e) {
    r = `throws ${e.name} ${e.code} ${e.message}`;
  }
  print(`${ns}.${name}(${args.map((a) => JSON.stringify(a)).join(', ')}) = ${r}`);
}

print('default is posix', path === path.posix, path.sep, path.delimiter);
print('cross links', path.posix.win32 === path.win32, path.win32.posix === path.posix, path.win32.win32 === path.win32);
print('require path/posix', require('path/posix') === path.posix, require('path/win32') === path.win32, require('node:path') === path);
print('seps', path.win32.sep, path.win32.delimiter, path.posix.sep, path.posix.delimiter);

// The drive-relative paths are on Z:, where no test runs from: win32 resolves one against the
// working directory when that is on its drive, and against the drive's root when not.
const singles = [
  '', '.', '..', '/', '//', '///', 'a', 'a/', 'a//', '/a', '/a/', '//a', '///a', 'a/b', 'a/b/', '/a/b',
  '/a/b/', 'a/./b', 'a/../b', '/a/../..', '/../a', '../a', '../../a/b', './a', './', './/', 'a/..', 'a/../',
  '/a/b/c/../../d', 'a/b/../../..', '.a', '..a', 'a.', 'a..', '.a.b', 'a.b.c', 'a.b/', '/a.b/c', '/a/b.c.d',
  'file.txt', '/file.txt/', '.bashrc', '/..', '/../', '/.', 'a\\b', 'a\\b\\', '\\', '\\\\', '\\a', 'Z:',
  'C:\\', 'C:/', 'Z:a', 'C:\\a', 'C:\\a\\', 'C:/a/b', 'c:\\a\\..\\..', 'Z:..\\a', '\\\\server\\share',
  '\\\\server\\share\\', '\\\\server\\share\\a\\b', '//server/share/a', '\\\\?\\C:\\a', '\\\\.\\pipe\\x',
  '\\\\server', '\\\\server\\', 'a:b', 'file:stream', '/a/b/c.', '/a/b/.c', 'x/..', '.../a', 'a/.../b',
  ' ', 'a b/c d.e', 'dir/file.tar.gz', '/foo/bar/baz/asdf/quux.html', 'C:\\path\\dir\\file.txt',
];

const fns = ['normalize', 'isAbsolute', 'dirname', 'basename', 'extname', 'parse', 'toNamespacedPath'];
for (const ns of ['posix', 'win32']) {
  for (const fn of fns) {
    for (const s of singles) call(ns, fn, [s]);
  }
}

const suffixes = [
  ['/a/b.txt', '.txt'], ['/a/b.txt', 'txt'], ['/a/b.txt', 'b.txt'], ['/a/b.txt', '.TXT'], ['b.txt', 'x.txt'],
  ['/a/b.txt/', '.txt'], ['aaa', 'a'], ['aaa', 'aaa'], ['aaa', 'aaaa'], ['a.b', ''], ['/', '/'], ['', ''],
  ['C:\\a\\b.txt', '.txt'], ['C:\\a\\b.txt', '.TXT'], ['\\\\srv\\share\\x.js', '.js'], ['a/b.js/', 'b.js'],
];
for (const ns of ['posix', 'win32']) {
  for (const args of suffixes) call(ns, 'basename', args);
}

const joins = [
  [], [''], ['', ''], ['.', '.'], ['a', 'b'], ['a/', 'b'], ['a', '/b'], ['/a', '/b/'], ['a', '..'], ['a', '../..'],
  ['/a', '../../..'], ['', 'a'], ['a', ''], ['/', 'a'], ['//', 'a'], ['a', '.', 'b', '..', 'c'], ['/a/', '//b//'],
  [' ', 'a'], ['a', ' '], ['C:', 'a'], ['C:\\', 'a'], ['\\\\server', 'share'], ['//server', 'share', 'x'],
  ['\\\\', 'server', 'share'], ['a\\b', 'c'], ['.', '/a'], ['..', 'a'], ['foo', '../../bar'], ['/foo', 'bar', 'baz/asdf', 'quux', '..'],
  ['//', '/', '//a'], ['C:a', 'b'], ['c:', '\\\\a'],
];
for (const ns of ['posix', 'win32']) {
  for (const args of joins) call(ns, 'join', args);
}

const resolves = [
  [], [''], ['/a/b', 'c'], ['/a/b', '/c'], ['/a/b', '../c'], ['/', '..'], ['/a', '', 'b'], ['a/b'], ['.'],
  ['/foo/bar', './baz'], ['/foo/bar', '/tmp/file/'], ['wwwroot', 'static_files/png/', '../gif/image.gif'],
  ['/a//b//', 'c//'], ['C:\\a', 'b'], ['C:\\a', 'D:\\b'], ['c:/ignore', 'd:\\a/b\\c/d', '\\e.exe'],
  ['c:/ignore', 'c:/some/file'], ['d:/ignore', 'd:some/dir//'], ['//server/share', '..', 'relative\\'],
  ['c:/', '//'], ['c:/', '//dir'], ['c:/', '//server/share'], ['c:/', '//server//share'], ['c:/', '///some//dir'],
  ['C:\\foo\\tmp.3\\', '..\\tmp.3\\cycles\\root.js'], ['\\\\.\\PHYSICALDRIVE0'], ['\\\\?\\PHYSICALDRIVE0'],
];
for (const ns of ['posix', 'win32']) {
  for (const args of resolves) call(ns, 'resolve', args);
}

const relatives = [
  ['/var/lib', '/var'], ['/var/lib', '/bin'], ['/var/lib', '/var/lib'], ['/var/lib', '/var/apache'],
  ['/var/', '/var/lib'], ['/', '/var/lib'], ['/foo/test', '/foo/test/bar/package.json'],
  ['/Users/a/web/b/test/mails', '/Users/a/web/b'], ['/foo/bar/baz-quux', '/foo/bar/baz'],
  ['/foo/bar/baz', '/foo/bar/baz-quux'], ['/baz-quux', '/baz'], ['/baz', '/baz-quux'], ['/page1/page2/foo', '/'],
  ['', ''], ['a', 'a'], ['a/b', 'a'], ['/a/b/', '/a/b/c/'],
  ['c:/blah\\blah', 'd:/games'], ['c:/aaaa/bbbb', 'c:/aaaa'], ['c:/aaaa/bbbb', 'c:/cccc'], ['c:/aaaa/bbbb', 'c:/aaaa/bbbb'],
  ['c:/aaaa/bbbb', 'c:/aaaa/cccc'], ['c:/aaaa/', 'c:/aaaa/cccc'], ['c:/', 'c:\\aaaa\\bbbb'], ['c:/aaaa/bbbb', 'd:\\'],
  ['c:/AaAa/bbbb', 'c:/aaaa/bbbb'], ['c:/aaaaa/', 'c:/aaaa/cccc'], ['C:\\foo\\bar\\baz\\quux', 'C:\\'],
  ['C:\\foo\\test', 'C:\\foo\\test\\bar\\package.json'], ['C:\\foo\\bar\\baz-quux', 'C:\\foo\\bar\\baz'],
  ['C:\\foo\\bar\\baz', 'C:\\foo\\bar\\baz-quux'], ['\\\\foo\\bar', '\\\\foo\\bar\\baz'], ['\\\\foo\\bar\\baz', '\\\\foo\\bar'],
  ['\\\\foo\\bar\\baz-quux', '\\\\foo\\bar\\baz'], ['\\\\foo\\bar\\baz', '\\\\foo\\bar\\baz-quux'], ['C:\\baz-quux', 'C:\\baz'],
  ['C:\\baz', 'C:\\baz-quux'], ['\\\\foo\\baz-quux', '\\\\foo\\baz'], ['\\\\foo\\baz', '\\\\foo\\baz-quux'],
  ['C:\\baz', '\\\\foo\\bar\\baz'], ['\\\\foo\\bar\\baz', 'C:\\baz'],
];
for (const ns of ['posix', 'win32']) {
  for (const args of relatives) call(ns, 'relative', args);
}

const formats = [
  { root: '/ignored', dir: '/home/user/dir', base: 'file.txt' }, { root: '/', base: 'file.txt', ext: 'ignored' },
  { root: '/', name: 'file', ext: '.txt' }, { name: 'file', ext: 'txt' }, { name: 'x', ext: '..' }, { dir: 'd' },
  { dir: 'd', name: 'n' }, { root: 'C:\\', name: 'f', ext: '.e' }, { dir: 'C:\\path\\dir', base: 'file.txt' }, {},
  { base: 'b', name: 'n', ext: '.e' }, { root: '/', dir: '/' , base: 'x'},
];
for (const ns of ['posix', 'win32']) {
  for (const o of formats) call(ns, 'format', [o]);
}

// Round trip: format(parse(p)).
for (const ns of ['posix', 'win32']) {
  const out = [];
  for (const s of singles) out.push(path[ns].format(path[ns].parse(s)));
  print(`${ns} round trip`, JSON.stringify(out));
}

// Validation errors.
for (const ns of ['posix', 'win32']) {
  call(ns, 'join', ['a', 1]);
  call(ns, 'resolve', [null]);
  call(ns, 'normalize', [undefined]);
  call(ns, 'basename', ['a', 1]);
  call(ns, 'relative', [{}, 'a']);
  call(ns, 'format', [null]);
  call(ns, 'format', ['str']);
  call(ns, 'dirname', [true]);
  call(ns, 'toNamespacedPath', [42]);
}

// The frame each validation error is thrown in, node's path.js function at its validate call.
for (const ns of ['posix', 'win32']) {
  for (const [name, args] of [
    ['join', ['a', 1]], ['resolve', ['a', null]], ['normalize', []], ['isAbsolute', [1]], ['dirname', [true]],
    ['basename', ['a', 1]], ['basename', [1]], ['extname', [1]], ['parse', [1]], ['relative', [{}, 'a']],
    ['relative', ['a', {}]], ['format', [null]],
  ]) {
    try {
      path[ns][name](...args);
      print(`${ns}.${name} frame: no throw`);
    } catch (e) {
      print(`${ns}.${name} frame:`, String(e.stack).split('\n').find((l) => l.trim().startsWith('at ')).trim());
    }
  }
}
