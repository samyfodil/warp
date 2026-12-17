// Errors the node layer creates while hot code runs: fs failures, JSON.parse failures, URL, Buffer,
// timers, stream and event errors: which fields they have, their classes, messages, codes and what
// survives JSON.stringify, spreading, instanceof, rethrow and cause chains.
const fs = require("fs");
const path = require("path");
const out = [];
function show(e) {
  return [e.constructor.name, e.name, e.message.replace(/\/[^ '"]*\//g, "<dir>/").replace(/[A-Z]:\\/g, "<drive>\\"), e.code, e.errno, e.syscall, typeof e.stack, e instanceof Error, Object.keys(e).sort().join("|")].join(";");
}
function tryFs(p) { try { fs.readFileSync(p); return "ok"; } catch (e) { return show(e); } }
let last;
for (let i = 0; i < 2000; i++) last = tryFs("/nonexistent/dir/file" + (i & 3));
out.push(last);
out.push(tryFs("/"));
out.push((function () { try { fs.statSync("/nonexistent"); } catch (e) { return show(e); } })());
out.push((function () { try { fs.readdirSync("/nonexistent"); } catch (e) { return show(e); } })());
out.push((function () { try { fs.mkdirSync("/proc/x/y"); } catch (e) { return show(e).replace(/ENOENT|EACCES|ENOTDIR/g, "E"); } })());
function jp(s) { try { return JSON.stringify(JSON.parse(s)); } catch (e) { return e.name; } }
for (let i = 0; i < 2000; i++) jp(i & 1 ? "{bad" : '{"a":1}');
out.push(["{bad", '{"a":1}', "", "[1,", "nul", '"\\x"', "{\"a\":1,}", "01", "1e", "[1]x"].map(jp).join(" | "));
function url(s) { try { return new URL(s).href; } catch (e) { return e.name + ":" + e.code + ":" + e.constructor.name; } }
for (let i = 0; i < 1000; i++) url(i & 1 ? "nope" : "http://a/b");
out.push([url("nope"), url("http://a b/"), url("http://x/ok?q=1#f"), url("")].join(" | "));
function buf(f) { try { return String(f()); } catch (e) { return e.name + ":" + e.code + ":" + e.message.slice(0, 50); } }
for (let i = 0; i < 1000; i++) buf(() => Buffer.alloc(i & 1 ? -1 : 2));
out.push([() => Buffer.alloc(-1), () => Buffer.from({}), () => Buffer.from("zz", "nope"), () => Buffer.alloc(2).readUInt32LE(0), () => Buffer.alloc(1).writeInt8(200, 0), () => Buffer.concat([1])].map(buf).join(" | "));
const e1 = new Error("base"); e1.code = "E_BASE";
const e2 = new Error("wrapped", { cause: e1 });
const e3 = Object.assign(new TypeError("typed"), { extra: [1, { x: 2 }] });
out.push(JSON.stringify(e1), JSON.stringify({ ...e3 }), e2.cause === e1, Object.getOwnPropertyNames(e2).sort().join(), String(e3), Object.prototype.toString.call(e3));
function thrower(n) { if (n % 500 == 499) throw new RangeError("r" + n); return n; }
let caught = 0;
for (let i = 0; i < 3000; i++) { try { thrower(i); } catch (e) { caught++; if (!(e instanceof RangeError) || e.message != "r" + i) out.push("BAD " + e.message); } }
out.push("caught " + caught);
class MyErr extends Error { constructor(m, c) { super(m); this.name = "MyErr"; this.c = c; } }
const me = new MyErr("mine", 7);
out.push(show(me), me.stack.split("\n")[0], me instanceof MyErr, JSON.stringify(me), Object.entries(me).join());
for (let i = 0; i < 1000; i++) { try { throw new MyErr("x", i); } catch (e) { if (e.c !== i) out.push("BAD c"); } }
function asyncErr() { return new Promise((_, rej) => setTimeout(() => rej(new Error("late")), 1)); }
asyncErr().catch(e => out.push("async " + e.message)).finally(() => {
  process.nextTick(() => { out.push("tick"); });
  setImmediate(() => {
    const ee = new (require("events"))();
    try { ee.emit("error", new Error("unhandled ee")); } catch (e) { out.push("ee " + e.message); }
    try { ee.emit("error", "str"); } catch (e) { out.push("ee2 " + e.code + " " + e.message.slice(0, 30)); }
    fs.readFile("/nonexistent/async", (err, data) => {
      out.push("cb " + show(err));
      fs.promises.readFile("/nonexistent/p").catch(pe => { out.push("promise " + show(pe)); console.log(out.join("\n")); });
    });
  });
});
