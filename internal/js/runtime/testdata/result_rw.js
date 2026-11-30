(function () {
var log = [];
Object.defineProperty(Object.prototype, "read", {set(v) { log.push("read " + v); }, configurable: true});
Object.defineProperty(Object.prototype, "written", {set(v) { log.push("written " + v); }, configurable: true});
var u = new Uint8Array(3), out = [];
for (var i = 0; i < 300; i++) {
  var r = i % 2 ? u.setFromHex("a1b2") : u.setFromBase64("AQID");
  if (i < 2 || i == 299) {
    var d = Object.getOwnPropertyDescriptor(r, "read"), e = Object.getOwnPropertyDescriptor(r, "written");
    out.push(Object.keys(r).join() + ":" + r.read + "," + r.written + ":" + d.writable + d.enumerable + d.configurable + e.writable + e.enumerable + e.configurable + ":" + (Object.getPrototypeOf(r) === Object.prototype) + ":" + u.join());
  }
}
r.extra = 1;
out.push(JSON.stringify(r), JSON.stringify(u.setFromHex("ff")), u.subarray(1).setFromBase64("////").written);
delete Object.prototype.read;
delete Object.prototype.written;
out.push(log.length);
return out.join("\n");
})()
