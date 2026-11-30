// The URL getters pathname, search, hash and searchParams read from hot code, across the changes that
// move what they answer.
function read(u) {
  let n = 0, s = '';
  for (let i = 0; i < 2000; i++) {
    n += u.pathname.length + u.search.length + u.hash.length;
    if (u.searchParams.has('a')) n++;
  }
  s = [u.pathname, u.search, u.hash].join('|');
  return n + ' ' + s;
}

const u = new URL('https://example.com/a/b?x=1&y=2#top');
print('fresh', read(u));
u.pathname = '/c d';
print('pathname set', read(u));
u.search = '?z=9';
print('search set', read(u), u.searchParams.get('z'));
u.hash = 'bottom';
print('hash set', read(u));
u.searchParams.append('a', '1');
print('params append', read(u), u.href);
u.searchParams.delete('z');
print('params delete', read(u), u.href);
u.searchParams.delete('a');
print('params empty', read(u), u.href);
u.href = 'http://other.org/p?q=1#h';
print('href set', read(u), u.searchParams.get('q'));
u.search = '';
print('search cleared', read(u), u.searchParams.has('q'));
const sp = u.searchParams;
print('same params', u.searchParams === sp, u.searchParams === sp);
class Sub extends URL { get extra() { return this.pathname + this.search; } }
const sub = new Sub('http://s.org/x?y=z');
print('sub', read(sub), sub.extra);
sub.searchParams.set('y', 'w');
print('sub set', read(sub), sub.extra);
const plain = Object.create(URL.prototype);
try { plain.pathname; } catch (e) { print('plain', e.constructor.name, e.message); }
try { plain.searchParams; } catch (e) { print('plain', e.constructor.name, e.message); }
print('parse', read(new URL('../up?k=v#f', 'http://base.com/dir/sub/')));

const bare = new URL('http://q.org/p');
const bp = bare.searchParams;
print('bare', read(bare));
bp.append('k', 'v');
print('bare append', read(bare), bare.search, bare.href);

let toStrings = 0;
const origToString = URLSearchParams.prototype.toString;
URLSearchParams.prototype.toString = function () { toStrings++; return origToString.call(this); };
const patched = new URL('http://a.com/p');
patched.searchParams.append('a', '1');
print('patched', toStrings, patched.pathname, patched.hash, toStrings);
print('patched search', patched.search, toStrings > 0);
URLSearchParams.prototype.toString = origToString;
