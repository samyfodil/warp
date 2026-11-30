// The buffer module's exports: their shape, kMaxLength and constants, INSPECT_MAX_BYTES, atob/btoa,
// isUtf8/isAscii, transcode, SlowBuffer.
const { format, inspect } = require('util');
const log = (...a) => print(format(...a));
const t = (f) => { try { const v = f(); return Buffer.isBuffer(v) ? `<${v.length}:${v.toString('hex')}>` : JSON.stringify(v); } catch (e) { return `${e.name} ${e.code} ${e.message}`; } };
const m = require('buffer');
log(Object.keys(m).join());
log(m.kMaxLength, m.kStringMaxLength, JSON.stringify(m.constants), m.Buffer === Buffer, typeof m.SlowBuffer, typeof m.Blob, typeof m.File, typeof m.resolveObjectURL);
log(m.INSPECT_MAX_BYTES, t(() => { m.INSPECT_MAX_BYTES = 3; return inspect(Buffer.from('abcdef')); }), t(() => { m.INSPECT_MAX_BYTES = -1; }), t(() => { m.INSPECT_MAX_BYTES = 'x'; }), (m.INSPECT_MAX_BYTES = 50));
log(t(() => m.atob('aGVsbG8=')), t(() => m.atob(' aGVs bG8 ')), t(() => m.atob('aGVsbG8')), t(() => m.atob('a')), t(() => m.atob('aGVsbG8===')), t(() => m.atob('a$b')), t(() => m.atob()), t(() => m.atob(undefined)), t(() => m.atob(null)), t(() => m.atob(12)));
log(t(() => m.btoa('hello')), t(() => m.btoa('ÿ')), t(() => m.btoa('Ā')), t(() => m.btoa()), t(() => m.btoa(null)), t(() => m.btoa(123)));
log(t(() => m.isUtf8(Buffer.from('héllo'))), t(() => m.isUtf8(Buffer.from([0xff]))), t(() => m.isUtf8(new ArrayBuffer(2))), t(() => m.isUtf8('x')), t(() => m.isAscii(Buffer.from('abc'))), t(() => m.isAscii(Buffer.from('é'))), t(() => m.isAscii(new Uint8Array([0x80]))));
log(t(() => m.transcode(Buffer.from('héllo'), 'utf8', 'latin1')), t(() => m.transcode(Buffer.from('hé'), 'utf8', 'ucs2')), t(() => m.transcode(Buffer.from([0x68, 0, 0xe9, 0]), 'ucs2', 'utf8')), t(() => m.transcode(Buffer.from('€'), 'utf8', 'ascii')), t(() => m.transcode(Buffer.from('a'), 'utf8', 'nope')), t(() => m.transcode('a', 'utf8', 'latin1')));
log(t(() => m.SlowBuffer(3)), t(() => new m.SlowBuffer(2)), t(() => m.SlowBuffer(-1)));
log(Object.prototype.toString.call(Buffer.alloc(1)), Buffer.alloc(1) instanceof Uint8Array, Buffer[Symbol.species] === Buffer);
