(async () => {
const log = (...a) => print(require('util').format(...a));
const te = new TextEncoder();
log(te.encoding, Array.from(te.encode('hé€😀')).join(), te.encode().length, Array.from(te.encode('\ud800x')).join());
const dst = new Uint8Array(5); log(JSON.stringify(te.encodeInto('a€😀', dst)), Array.from(dst).join());
try { te.encodeInto('x', []); } catch (e) { log(e.code, e.message); }
const td = new TextDecoder(); log(td.encoding, td.fatal, td.ignoreBOM, td.decode(new Uint8Array([0xef,0xbb,0xbf,104,105])), td.decode());
log(new TextDecoder('utf-8', { ignoreBOM: true }).decode(new Uint8Array([0xef,0xbb,0xbf,104])).length);
const sd = new TextDecoder(); log(JSON.stringify(sd.decode(new Uint8Array([0xe2, 0x82]), { stream: true })), JSON.stringify(sd.decode(new Uint8Array([0xac]), { stream: true })), JSON.stringify(sd.decode()));
log(JSON.stringify(new TextDecoder().decode(new Uint8Array([0xe2, 0x82]))), JSON.stringify(new TextDecoder().decode(new Uint8Array([0xf0, 0x9f, 0x98, 0x41]))));
try { new TextDecoder('utf-8', { fatal: true }).decode(new Uint8Array([0xff])); } catch (e) { log(e.name, e.code, e.message); }
try { new TextDecoder('bogus'); } catch (e) { log(e.name, e.code, e.message); }
try { new TextDecoder('replacement'); } catch (e) { log(e.name, e.code, e.message); }
try { td.decode('str'); } catch (e) { log(e.code, e.message); }
for (const l of [' UTF8 ', 'latin1', 'utf-16', 'UTF-16BE', 'windows-1252', 'shift_jis', 'gbk', 'big5', 'euc-kr', 'iso-8859-2', 'x-user-defined', 'koi8-r']) {
  try { const d = new TextDecoder(l); log(l, d.encoding); } catch (e) { log(l, 'ERR', e.message); }
}
log(new TextDecoder('utf-16le').decode(new Uint8Array([0xff,0xfe,0x68,0,0x3d,0xd8,0x00,0xde])), new TextDecoder('utf-16be').decode(new Uint8Array([0,0x68,0xd8,0x3d])).length);
log(new TextDecoder('windows-1252').decode(new Uint8Array([0x80, 0x41, 0xe9])), new TextDecoder('shift_jis').decode(new Uint8Array([0x82, 0xa0])), new TextDecoder('latin1').decode(new Uint8Array([0x9f])).charCodeAt(0));
log(new TextDecoder().decode(new Uint16Array([0x6968])), new TextDecoder().decode(new DataView(new Uint8Array([104,105]).buffer)));
log(te); log(td);
const ts = new TextEncoderStream(); const w = ts.writable.getWriter(); w.write('a\ud83d'); w.write('\ude00b'); w.close();
const out = []; for await (const c of ts.readable) out.push(Array.from(c).join(' ')); log(out.join(' | '));
const ds = new TextDecoderStream(); const dw = ds.writable.getWriter(); dw.write(new Uint8Array([0xe2, 0x82])); dw.write(new Uint8Array([0xac, 0x41])); dw.close();
const dout = []; for await (const c of ds.readable) dout.push(c); log(JSON.stringify(dout), ds.encoding, ds.fatal, ds.ignoreBOM);
log(ts); log(new TextDecoderStream('utf-16le', { fatal: true }));
log(Object.getOwnPropertyNames(TextDecoder.prototype).sort().join(), Object.getOwnPropertyNames(TextEncoder.prototype).sort().join());
const { TextDecoder: UD, TextEncoder: UE } = require('util'); log(UD === TextDecoder, UE === TextEncoder);
try { TextDecoder.prototype.decode.call({}, new Uint8Array(1)); } catch (e) { log(e.code, e.message); }
for (const opts of [5, 'x', null, function () {}, { stream: 0 }]) {
  try { log(JSON.stringify(new TextDecoder().decode(new Uint8Array([104]), opts))); } catch (e) { log(e.code, e.message); }
  try { log(JSON.stringify(new TextDecoder('utf-16le').decode(new Uint8Array([104, 0]), opts))); } catch (e) { log(e.code, e.message); }
}
for (const label of ['utf-8', 'utf-16le']) {
  const ab = new ArrayBuffer(4); new Uint8Array(ab).set([104, 0, 105, 0]);
  try { log(JSON.stringify(new TextDecoder(label).decode(new Uint8Array(ab), { get stream() { ab.transfer(); return false; } }))); } catch (e) { log(e.code, e.message); }
}
try { new TextDecoder().decode('str', { get stream() { log('stream read'); return false; } }); } catch (e) { log(e.code); }
try { log(JSON.stringify(new TextDecoder('windows-1252').decode(new Uint8Array([0x80]), 5))); } catch (e) { log(e.code); }
{ const d = new TextDecoder('utf-16le'); log(JSON.stringify(d.decode(new Uint8Array([104]), null)), JSON.stringify(d.decode(new Uint8Array([0])))); }
{ let n = 0; const d = new TextDecoder(); const o = { get stream() { n++; return true; } }; d.decode(new Uint8Array([104]), o); d.decode(new Uint8Array([105]), o); log(n); }
{
  const b = new TextEncoder().encode('héllo €'.repeat(2000)); const s = new TextDecoder().decode(b); b[0] = 74;
  log(s.length, s.slice(0, 8), s.charCodeAt(1), s === 'héllo €'.repeat(2000));
  const bad = new Uint8Array([0xef, 0xbb, 0xbf, 0x61, 0xff, 0xe2, 0x82, 0x62, 0xf0, 0x9f, 0x98]);
  log(JSON.stringify(new TextDecoder().decode(bad)), JSON.stringify(new TextDecoder('utf-8', { ignoreBOM: true }).decode(bad)));
  try { new TextDecoder('utf-8', { fatal: true }).decode(bad); } catch (e) { log(e.code); }
  const d = new TextDecoder(); log(JSON.stringify(d.decode(bad.subarray(0, 7), { stream: true }) + d.decode(new Uint8Array([0xac, 0x62]))));
  log(JSON.stringify(new TextDecoder().decode(new Uint8Array([0xed, 0xa0, 0x80, 0x41]))), new TextDecoder().decode(new Uint8Array(0)) === '');
}
// Input that is no BufferSource: each decode words it its own way, and a stream: true call leaves the
// fast paths for good.
{
  const bad = (d, ...a) => { try { log(JSON.stringify(d.decode(...a))); } catch (e) { log(e.code, e.message); } };
  const d = new TextDecoder();
  bad(d, 5); bad(d, undefined, 5); bad(d, 5, { stream: true }); bad(d, 'x'); bad(d, undefined, 5);
  for (const enc of ['utf-8', 'windows-1252', 'utf-16le']) {
    bad(new TextDecoder(enc, { fatal: enc === 'utf-8' }), {});
    const s = new TextDecoder(enc); bad(s, new Uint8Array([65]), { stream: true }); bad(s, null);
  }
  for (const enc of ['utf-8', 'windows-1252']) {
    const ts = new TextDecoderStream(enc);
    const read = ts.readable.getReader().read().catch((e) => e.code);
    await ts.writable.getWriter().write(5).catch((e) => log('stream', enc, e.code, e.message));
    log('read', await read);
  }
}
})();
