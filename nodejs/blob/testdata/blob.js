(async () => {
  const log = (...a) => print(require('util').format(...a));
  const b = new Blob(['hé', new Uint8Array([33, 34]), 'x\n'], { type: 'Text/Plain' });
  log(b.size, b.type, Object.prototype.toString.call(b), b instanceof Blob);
  log(await b.text(), JSON.stringify(Array.from(await b.bytes())), (await b.arrayBuffer()).byteLength);
  const s = b.slice(1, -1, 'A/B');
  log(s.size, s.type, JSON.stringify(await s.text()));
  log(b.slice(-3).size, b.slice(10).size, b.slice(2, 1).size);
  const chunks = []; for await (const c of b.stream()) chunks.push(c.length); log(chunks.join(','));
  const f = new File(['abc'], 'a.txt', { type: 'text/x', lastModified: 42 });
  log(f.name, f.lastModified, f.size, f.type, f instanceof Blob, f instanceof File, Object.prototype.toString.call(f));
  try { new File(['x']); } catch (e) { log(e.code, e.message); }
  try { new Blob('str'); } catch (e) { log(e.code, e.message); }
  try { new Blob([], { endings: 'bad' }); } catch (e) { log(e.code, e.message); }
  log(new Blob(['\ud800x']).size, await new Blob([new Uint8Array([0xef,0xbb,0xbf,0x41,0xf0,0x9f,0x98])]).text());
  const u = URL.createObjectURL(b); log(u.startsWith('blob:nodedata:'), u.length);
  const { resolveObjectURL, Blob: BB, File: FF } = require('buffer');
  const back = resolveObjectURL(u); log(back.size, back.type, await back.text());
  URL.revokeObjectURL(u); log(resolveObjectURL(u));
  log(BB === Blob, FF === File);
  log(b); log(f);
  log(Object.getOwnPropertyNames(Blob.prototype).sort().join(), Object.getOwnPropertyNames(File.prototype).sort().join());
  log(new Blob([' '], { type: 'aé' }).type === '', Blob.length, File.length);
  const sc = structuredClone(b); log(sc.size, await sc.text());
})();
