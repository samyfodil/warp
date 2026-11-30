// The URL class's repeated parses (a cache of parsed records): equal inputs, with and without a base,
// give equal and independent URLs, a setter on one leaving the next untouched; failures stay
// failures; more distinct inputs than the cache holds parse the same the second time round.
const log = (...a) => print(require('util').format(...a));
const inputs = ['http://localhost:3000/', '/_next/static/x.js?v=1#h', 'HTTPS://Ex.com:443/a/../b', 'file:///tmp/a b', 'not a url', 'ws://[::1]:80/p'];
for (let round = 0; round < 2; round++) {
  const out = [];
  for (const s of inputs) {
    for (const base of [undefined, 'http://n/', 'bad base']) {
      try { const u = base === undefined ? new URL(s) : new URL(s, base); out.push(u.href + ' ' + u.pathname + ' ' + u.port); } catch (e) { out.push(e.code); }
      out.push(URL.canParse(s, base), String(URL.parse(s, base)?.host));
    }
  }
  log(round, out.join(' | '));
}
const a = new URL('http://h/x?q=1'); a.pathname = '/changed'; a.searchParams.append('z', '2');
const b = new URL('http://h/x?q=1'); log(a.href, b.href, b.search, [...b.searchParams].join());
const hrefs = []; for (let i = 0; i < 600; i++) hrefs.push(new URL('/p' + (i % 300), 'http://h/').pathname);
const again = []; for (let i = 0; i < 300; i++) again.push(new URL('/p' + i, 'http://h/').pathname);
log(hrefs.length, hrefs[299], hrefs[599], again.join() === hrefs.slice(0, 300).join());
