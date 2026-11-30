(function(){
var out = [];
function hex(u) { var s = ""; for (var i = 0; i < u.length; i++) s += (u[i] + 256).toString(16).slice(1); return s; }
function run(f) { try { return f(); } catch (e) { return e.constructor.name; } }
var warm = 0;
for (var i = 0; i < 300; i++) {
  var u = Uint8Array.fromBase64("QUJDRA=="); warm += u.length + u[0];
  var h = Uint8Array.fromHex("00ff10"); warm += h[1];
  var t = new Uint8Array(8); var r = t.setFromBase64("QUJD"); warm += r.read + r.written;
  r = t.setFromHex("aabb"); warm += r.read + r.written + t.toBase64().length + t.toHex().length;
}
out.push(warm);
var b64 = ["", "AAAA", "QQ==", "QQ", "QUI=", "QUI", "QUJD", "QQ===", "Q", "Q===", "QR==", "QUJ=", "QUK=", " Q Q = = ", "QUJD\n", "\tQU\fJD\r", "QU\vJD", "-_-_", "+/+/",
  "QUJDRA==", "QUJDRA", "QUJDREU", "QUJDREU=", "=", "==", "A=B=", "QQ==QQ==", "QQ= =", "QQ==\n", "é", "QUJDé", "QQ==x", "Zm9vYmFy", "Zm9vYg==", "Zm9vYmE=", "Zm9v YmFy",
  "AA==AA==", "AAA=A", "A", "AB", "ABC", "AB==", "ABC=", "AB=", "ABCD=", "=AAA", "AAAA ="];
var opts = [undefined, {}, {lastChunkHandling: "strict"}, {lastChunkHandling: "stop-before-partial"}, {lastChunkHandling: "loose"}, {alphabet: "base64url"}, {alphabet: "base64url", lastChunkHandling: "strict"},
  {alphabet: "other"}, {lastChunkHandling: "bogus"}, {alphabet: 5}, null, 5];
for (var s of b64) for (var o of opts) {
  out.push("F|" + JSON.stringify(s) + "|" + JSON.stringify(o) + "|" + run(function () { return hex(Uint8Array.fromBase64(s, o)); }));
  for (var n of [0, 1, 2, 3, 4, 8]) {
    var t = new Uint8Array(n).fill(0xee);
    out.push("S|" + JSON.stringify(s) + "|" + JSON.stringify(o) + "|" + n + "|" + run(function () { var r = t.setFromBase64(s, o); return r.read + "," + r.written; }) + "|" + hex(t));
  }
}
var hx = ["", "00", "0a1B", "abc", "zz", "0g", "g0", "AB cd", " 00", "00 ", "é", "abé", "abcé", "😀", "ab😀", "\ud800a", "0123456789abcdefABCDEF", "/0", ":0", "`0", "@0", "G0", "abcdz0"];
for (var s of hx) {
  out.push("FH|" + JSON.stringify(s) + "|" + run(function () { return hex(Uint8Array.fromHex(s)); }));
  for (var n of [0, 1, 2, 3, 8]) {
    var t = new Uint8Array(n).fill(0xee);
    out.push("SH|" + JSON.stringify(s) + "|" + n + "|" + run(function () { var r = t.setFromHex(s); return r.read + "," + r.written; }) + "|" + hex(t));
  }
}
for (var k = 0; k < 8; k++) {
  var a = new Uint8Array(k); for (var j = 0; j < k; j++) a[j] = (j * 91 + 250) & 255;
  for (var o of [undefined, {}, {alphabet: "base64url"}, {omitPadding: true}, {alphabet: "base64url", omitPadding: true}, {omitPadding: false}, {alphabet: "x"}, null, 5])
    out.push("T|" + k + "|" + JSON.stringify(o) + "|" + run(function () { return a.toBase64(o); }));
}
var u = new Uint8Array([0xfb, 0xff, 0xbf, 0xfe]);
out.push(u.toBase64(), u.toBase64({alphabet: "base64url"}), u.toBase64({alphabet: "base64url", omitPadding: true}));
var tb = new Uint8Array(new ArrayBuffer(8, {maxByteLength: 16}));
var got = run(function () { return tb.toBase64({get alphabet() { tb.buffer.resize(2); return "base64"; }}); });
out.push(got, tb.length);
var db = new Uint8Array(4);
out.push(run(function () { return db.toBase64({get alphabet() { db.buffer.transfer(); return "base64"; }}); }));
var sb = new Uint8Array(new SharedArrayBuffer(4)); sb[0] = 1;
out.push(sb.toBase64(), sb.toHex(), run(function () { var r = sb.setFromHex("ffee"); return r.read + "," + r.written; }), sb.toHex());
out.push(run(function () { Uint8Array.prototype.setFromHex.call([1], "00"); }), run(function () { Uint8Array.prototype.setFromHex.call(new Int8Array(2), "00"); }), run(function () { return Uint8Array.fromHex(5); }), run(function () { return Uint8Array.fromBase64(); }));
out.push(Object.getPrototypeOf(Uint8Array.fromHex("00")) === Uint8Array.prototype, Uint8Array.fromHex.call(Int8Array, "00").constructor.name, Object.keys(new Uint8Array(2).setFromHex("00")).join(), JSON.stringify(new Uint8Array(2).setFromHex("00")));
var big = Uint8Array.fromBase64("QUJD".repeat(300000)); out.push(big.length, big[5], big[big.length - 1]);
var bigh = Uint8Array.fromHex("ff".repeat(1100000)); out.push(bigh.length);
var tgt = new Uint8Array(1000000); var rr = tgt.setFromBase64("QUJD".repeat(300000)); out.push(rr.read, rr.written);
out.push(new Uint8Array(1200000).fill(7).toBase64().length);
return out.join("\n");
})()
