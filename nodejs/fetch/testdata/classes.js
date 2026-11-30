(async () => {
  const log = (...a) => print(require('util').format(...a));
  const h = new Headers({ 'Content-Type': 'text/html', 'X-A': ' 1 ' });
  h.append('x-a', '2'); h.append('Set-Cookie', 'a=1'); h.append('set-cookie', 'b=2');
  log([...h].map(x => x.join('=')).join(' | '), h.get('X-A'), h.has('content-type'), JSON.stringify(h.getSetCookie()));
  log([...h.keys()].join(','), Object.prototype.toString.call(h.entries()));
  try { h.append('bad name', 'x'); } catch (e) { log(e.constructor.name, e.message); }
  try { new Headers([['a']]); } catch (e) { log(e.message); }
  try { Headers.prototype.get.call({}, 'x'); } catch (e) { log(e.code, e.message); }
  log(h);
  const req = new Request('http://example.com/a?b#c', { method: 'post', body: 'hi', headers: { 'X-Y': 'z' } });
  log(req.method, req.url, req.headers.get('content-type'), req.headers.get('x-y'), req.mode, req.credentials, req.cache, req.redirect, req.referrer, req.bodyUsed, req.duplex);
  log(await req.text(), req.bodyUsed);
  try { await req.text(); } catch (e) { log(e.message); }
  try { new Request('/rel'); } catch (e) { log(e.message, e.cause && e.cause.code); }
  try { new Request('http://x', { method: 'GET', body: 'x' }); } catch (e) { log(e.message); }
  try { new Request('http://x', { method: 'TRACE' }); } catch (e) { log(e.message); }
  try { new Request('http://x', { mode: 'bogus' }); } catch (e) { log(e.message); }
  const r2 = new Request(req.url, { method: 'PUT', body: new Uint8Array([104, 105]) });
  const r3 = r2.clone(); log(await r3.text(), await r2.text());
  const res = new Response('{"a":1}', { status: 201, statusText: 'Made', headers: { 'X-R': '1' } });
  log(res.status, res.ok, res.statusText, res.type, res.url, res.redirected, res.headers.get('content-type'), res.headers.get('x-r'));
  log(JSON.stringify(await res.json()));
  log(Response.error().type, Response.error().status, Response.redirect('http://a/b', 301).headers.get('location'));
  const j = Response.json({ x: [1, 2] }, { status: 202 }); log(j.status, j.headers.get('content-type'), await j.text());
  try { new Response('x', { status: 204 }); } catch (e) { log(e.message); }
  try { new Response(null, { status: 99 }); } catch (e) { log(e.constructor.name, e.message); }
  const fd = new FormData(); fd.append('a', '1'); fd.append('f', new Blob(['xyz'], { type: 'text/plain' }), 'n.txt'); fd.append('a', '2');
  log(fd.get('a'), fd.getAll('a').join(), fd.has('f'), fd.get('f').name, fd.get('f').size, [...fd.keys()].join());
  const fr = new Response(fd); const ct = fr.headers.get('content-type'); log(ct.slice(0, 42), ct.length);
  const parsed = await fr.formData(); log(parsed.get('a'), parsed.get('f').name, await parsed.get('f').text(), parsed.get('f').type);
  const ue = new Response(new URLSearchParams('x=1&y=%20two+3')); log(ue.headers.get('content-type'), JSON.stringify([...(await ue.formData())]));
  log((await new Response(new Blob(['abc'], { type: 'a/b' })).blob()).type, (await new Response('xyz').arrayBuffer()).byteLength, Array.from(await new Response('xy').bytes()).join());
  const rs = new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('st')); c.enqueue(new TextEncoder().encode('ream')); c.close(); } }));
  log(await rs.text());
  log(typeof fetch, fetch.length, Object.getOwnPropertyNames(Request.prototype).length, Object.getOwnPropertyNames(Response.prototype).sort().join());
  log(new Response('x'));
  const fd2 = new FormData(); fd2.append('a', '1'); fd2.append('f', new File(['xyz'], 'n.txt', { type: 'text/plain', lastModified: 7 }));
  log(fd2);
})();
