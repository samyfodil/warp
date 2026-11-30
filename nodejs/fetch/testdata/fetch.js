const http = require('http'), zlib = require('zlib');
const srv = http.createServer((req, res) => {
  let body = '';
  req.on('data', (c) => body += c);
  req.on('end', () => {
    if (req.url === '/redir') { res.writeHead(302, { location: '/echo' }); return res.end(); }
    if (req.url === '/gz') { res.writeHead(200, { 'content-encoding': 'gzip', 'content-type': 'text/plain' }); return res.end(zlib.gzipSync('compressed hello')); }
    if (req.url === '/slow') { res.writeHead(200); res.write('part1'); setTimeout(() => res.end('part2'), 300); return; }
    if (req.url === '/cookies') { res.setHeader('set-cookie', ['a=1', 'b=2']); return res.end('c'); }
    res.writeHead(200, { 'content-type': 'application/json', 'x-custom': 'yes' });
    const h = { ...req.headers }; delete h.host; delete h.connection;
    res.end(JSON.stringify({ method: req.method, url: req.url, body, headers: h }));
  });
});
srv.listen(0, '127.0.0.1', async () => {
  const base = `http://127.0.0.1:${srv.address().port}`;
  const log = (...a) => print(require('util').format(...a));
  try {
    let r = await fetch(base + '/echo?x=1');
    log(r.status, r.statusText, r.ok, r.url === base + '/echo?x=1', r.headers.get('content-type'), r.headers.get('x-custom'), r.type, r.redirected);
    log(JSON.stringify(await r.json()));
    r = await fetch(base + '/post', { method: 'POST', body: JSON.stringify({ a: 1 }), headers: { 'content-type': 'application/json', 'X-Test': 't' } });
    log(JSON.stringify(await r.json()));
    r = await fetch(base + '/redir'); log(r.status, r.redirected, r.url === base + '/echo', (await r.json()).url);
    r = await fetch(base + '/redir', { redirect: 'manual' }); log(r.status, r.headers.get('location'), r.redirected);
    try { await fetch(base + '/redir', { redirect: 'error' }); } catch (e) { log(e.name, e.message, e.cause && e.cause.message); }
    r = await fetch(base + '/gz'); log(r.headers.get('content-encoding'), await r.text());
    r = await fetch(base + '/cookies'); log(JSON.stringify(r.headers.getSetCookie()), r.headers.get('set-cookie'));
    r = await fetch(base + '/slow'); const chunks = []; for await (const c of r.body) chunks.push(new TextDecoder().decode(c)); log(chunks.join('+'));
    const ac = new AbortController(); const p = fetch(base + '/slow', { signal: ac.signal }); ac.abort();
    try { await p; } catch (e) { log('aborted', e.name, e.message); }
    try { await fetch('http://127.0.0.1:1/'); } catch (e) { log(e.name, e.message, e.cause.message); }
    const closed = await new Promise((res) => { const s2 = require('net').createServer(); s2.listen(0, '127.0.0.1', () => { const p = s2.address().port; s2.close(() => res(p)); }); });
    try { await fetch('http://127.0.0.1:' + closed + '/'); } catch (e) { log(e.name, e.message, e.cause.code, e.cause.syscall, e.cause.errno < 0, e.cause.message === 'connect ECONNREFUSED 127.0.0.1:' + closed, e.cause.address, e.cause.port === closed); }
    r = await fetch(base + '/raw', { method: 'POST', body: 'b', headers: { 'X-Mixed-Case': '1' } }); log(JSON.stringify((await r.json()).headers));
    r = await fetch(base + '/stream', { method: 'POST', body: new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('s1')); c.enqueue(new TextEncoder().encode('s2')); c.close(); } }), duplex: 'half' });
    log((await r.json()).body);
    r = await fetch(new Request(base + '/req', { method: 'PUT', body: 'rb' })); log(JSON.stringify(await r.json()));
    const fd = new FormData(); fd.append('k', 'v');
    r = await fetch(base + '/fd', { method: 'POST', body: fd }); const j = await r.json(); log(j.body.includes('name="k"'), j.headers['content-type'].startsWith('multipart/form-data; boundary=----formdata-undici-0'));
  } catch (e) { log('ERR', e, e.cause); }
  srv.close();
});
