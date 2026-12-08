// TextEncoder.prototype.encode and encodeInto, whose hot calls machine code answers (js.FastEncode,
// js.FastEncodeInto). encode: ASCII, multi-byte sequences, lone surrogates, a rope, sources past what
// machine code takes, sources that are not strings, the answer's buffer. encodeInto: ASCII, two-,
// three- and four-byte sequences, lone surrogates, destinations that cut a sequence, a subarray, a
// rope, Buffer and subclass destinations, the answer an ordinary object; and the calls the Go function
// answers: other kinds, a source that is not a string, receivers that are not encoders, resizable and
// detached buffers.
const log = (...a) => print(require('util').format(...a));
const te = new TextEncoder();
(function(){

var out = [];
function show(u) { return Array.prototype.join.call(u, ","); }
function enc(s, u) { var r = te.encodeInto(s, u); return r.read + "/" + r.written; }
var u = new Uint8Array(32);
for (var i = 0; i < 300; i++) enc("hello world, abc" + (i % 3), u);
out.push(enc("hello world, abc", u), show(u.subarray(0, 18)));
out.push(enc("abc", new Uint8Array(2)), enc("", new Uint8Array(2)), enc("abcdefghijklmnopqrstuvwxyz0123456789", new Uint8Array(20)));
var e = new Uint8Array(10); out.push(enc("\ud800x\udc00", e), show(e));
out.push(enc("\u00e9\ud83d\ude00a", new Uint8Array(5)), enc("\u00e9\ud83d\ude00a", new Uint8Array(6)), enc("\u00e9\ud83d\ude00a", new Uint8Array(7)));
var a8 = new Uint8Array(16); out.push(enc("ab\u00e9\u4e2d\ud83d\ude00z\udbff", a8), show(a8));
var b = new Uint8Array(8); out.push(enc("xy", b.subarray(3)), show(b));
var p = new Uint8Array(3); out.push(enc("\u4e2d\u4e2d", p), enc("a\u4e2d", p), enc("\u00e9\u00e9", p), enc("ab\u00e9", p));
var r = te.encodeInto("ab", new Uint8Array(4)); out.push(Object.keys(r).join(), Object.getPrototypeOf(r) === Object.prototype, JSON.stringify(r));
r.read = 7; out.push(JSON.stringify(r), delete r.written, JSON.stringify(Object.getOwnPropertyDescriptor(r, "read")));
var rope = "abc"; for (var k = 0; k < 5; k++) rope += "defgh" + k; out.push(enc(rope, new Uint8Array(64)));
try { te.encodeInto("x", new Int8Array(4)); out.push("no"); } catch (x) { out.push(x.constructor.name); }
try { te.encodeInto(1, new Uint8Array(4)); out.push("no"); } catch (x) { out.push(x.constructor.name); }
try { te.encodeInto.call({}, "x", new Uint8Array(4)); out.push("no"); } catch (x) { out.push(x.constructor.name); }
try { te.encodeInto("x"); out.push("no"); } catch (x) { out.push(x.constructor.name); }
var rab = new Uint8Array(new ArrayBuffer(8, {maxByteLength: 16})); out.push(enc("abcdef", rab));
try { te.encodeInto("x", new Uint8ClampedArray(4)); out.push("no"); } catch (x) { out.push(x.constructor.name); }
var ab = new ArrayBuffer(4); var dv = new Uint8Array(ab); ab.transfer(); out.push(enc("abc", dv));
var big = new Uint8Array(1000); var s = ""; for (var k = 0; k < 100; k++) s += "x\u00e9yz\u4e2d"; out.push(enc(s, big), big[997], big[998], big[999]);
log(out.join("\n"));
})();
(function(){

var out = [];
function show(u) { return Array.prototype.join.call(u, ","); }
for (var i = 0; i < 300; i++) te.encode("abc" + i);
var cases = ["", "a", "hello world, abc", "\u00e9", "\ud83d\ude00", "\ud800", "x\udc00y", "ab\u00e9\u4e2d\ud83d\ude00z\udbff", "0123456789abcdefghij\u00e9"];
for (var s of cases) { var u = te.encode(s); out.push(u.length + ":" + show(u)); }
var u = te.encode("abcdef");
out.push(Object.getPrototypeOf(u) === Uint8Array.prototype, u.buffer instanceof ArrayBuffer, u.buffer.byteLength, u.byteOffset, Object.getPrototypeOf(u.buffer) === ArrayBuffer.prototype, u.buffer.resizable, ArrayBuffer.isView(u));
u[0] = 65; out.push(show(new Uint8Array(u.buffer)));
var rope = "abc"; for (var k = 0; k < 5; k++) rope += "defgh" + k; out.push(te.encode(rope).length);
out.push(te.encode("x".repeat(5000)).length, te.encode("y".repeat(4096)).length, te.encode("\u00e9".repeat(2048)).length);
out.push(te.encode(12).length, te.encode().length, te.encode({toString(){return "zz"}}).length);
var bufs = []; for (var i = 0; i < 200; i++) bufs.push(te.encode("buf" + i)); out.push(show(bufs[150]), bufs[199].buffer !== bufs[198].buffer);
var u2 = te.encode("hello"); u2.buffer.transfer(); out.push(u2.length);
out.push(JSON.stringify(Object.getOwnPropertyNames(te.encode("a"))));
try { TextEncoder.prototype.encode.call({}, "x"); out.push("no"); } catch (e) { out.push(e.constructor.name); }
function digest(u) { var h = 0; for (var i = 0; i < u.length; i++) h = (h * 31 + u[i]) >>> 0; return u.length + "#" + h; }
var bigs = "é\ud800z😀".repeat(600) + "\udc00"; var bu = te.encode(bigs);
out.push(digest(bu), show(bu.subarray(0, 12)), show(bu.subarray(bu.length - 4)));
var bigRope = ""; for (var k = 0; k < 900; k++) bigRope += "ab中" + k; var br = te.encode(bigRope);
out.push(digest(br), new TextDecoder().decode(br) === bigRope, Object.getPrototypeOf(br) === Uint8Array.prototype, br.buffer.byteLength);
out.push(digest(te.encode({ toString() { return "\ud83d".repeat(3000); } })), digest(te.encode("😀".repeat(2000) + "\ud83d")));
log(out.join("\n"));
})();
class TE extends TextEncoder {}
const sub = new TE();
for (let i = 0; i < 200; i++) sub.encodeInto("abc" + i, new Uint8Array(8));
log(JSON.stringify(sub.encodeInto("abcd", new Uint8Array(3))), JSON.stringify(te.encodeInto("x\u00e9", Buffer.alloc(3))));
const u = new Uint8Array(4); Object.setPrototypeOf(u, Object.prototype); log(JSON.stringify(te.encodeInto("ab", u)));
for (const [s, d] of [[1, new Uint8Array(2)], ["x", new Int8Array(2)], ["x", []], ["x", undefined]]) {
  try { te.encodeInto(s, d); log("no"); } catch (e) { log(e.name, e.code, e.message); }
}
for (const recv of [{}, Object.create(TextEncoder.prototype), null]) {
  try { TextEncoder.prototype.encodeInto.call(recv, "x", new Uint8Array(2)); log("no"); } catch (e) { log(e.name); }
}
log(te.encoding, sub.encoding, sub instanceof TextEncoder);
