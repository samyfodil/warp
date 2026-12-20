// Event loop ordering that a change to timers, errors or the loop's bookkeeping could disturb: nextTick vs
// promise jobs vs timers vs immediates, timers with equal delays, clear/refresh inside callbacks,
// intervals, unref, errors thrown from each kind of callback, and the order things print.
const out = [];
const log = (s) => out.push(s);
log("sync1");
process.nextTick(() => log("tick1"));
Promise.resolve().then(() => log("promise1")).then(() => log("promise2"));
process.nextTick(() => { log("tick2"); Promise.resolve().then(() => log("promise-in-tick")); process.nextTick(() => log("tick-in-tick")); });
queueMicrotask(() => { log("microtask"); process.nextTick(() => log("tick-in-microtask")); });
(async () => { log("async-start"); await null; log("async-after-await"); await new Promise(r => setTimeout(r, 45)); log("async-after-timer"); })();
log("sync2");

const order = [];
for (let i = 0; i < 5; i++) setTimeout(() => order.push("a" + i), 100);
for (let i = 0; i < 3; i++) setTimeout(() => order.push("b" + i), 100);
setTimeout(() => order.push("c"), 100);
const t = setTimeout(() => order.push("cleared"), 200);
setTimeout(() => clearTimeout(t), 50);
const r = setTimeout(() => order.push("refreshed"), 90);
// The nested block is due 240ms after the refresh, so it runs after the refreshed timer however late
// a busy machine runs the refresh; the unref'd timer and the one keeping the loop alive past it are due
// after the nested block, so they run after its timer and immediate however late it runs.
const nested = () => {
  setTimeout(() => order.push("nested-timeout"), 0); setImmediate(() => order.push("nested-immediate")); process.nextTick(() => order.push("nested-tick"));
  const un = setTimeout(() => order.push("unref'd should still run while loop alive"), 100); un.unref();
  setTimeout(() => { process.exitCode = 3; }, 150);
};
setTimeout(() => { r.refresh(); setTimeout(nested, 240); }, 60);
let n = 0;
const ivs = [];
const iv = setInterval(() => { ivs.push("iv" + n); if (++n == 3) clearInterval(iv); }, 45);

let errs = [];
process.on("uncaughtException", (e, origin) => { errs.push(e.message + "@" + origin); });
setTimeout(() => { throw new Error("from-timeout"); }, 220);
setImmediate(() => { throw new Error("from-immediate"); });
process.nextTick(() => { throw new Error("from-tick"); });
Promise.resolve().then(() => { throw new Error("from-promise-then"); }).catch(e => errs.push("caught " + e.message));
setTimeout(() => { Promise.reject(new Error("unhandled-rejection")); }, 240);
process.on("unhandledRejection", (e) => errs.push("unhandled " + e.message));
process.on("exit", (code) => { log("exit " + code); process.exitCode = 0; console.log(out.join("\n")); console.log(order.join()); console.log(ivs.join()); console.log(errs.join("\n")); });
const { EventEmitter } = require("events");
const ee = new EventEmitter();
ee.on("x", () => log("ee1"));
ee.once("x", () => log("ee-once"));
ee.prependListener("x", () => log("ee-first"));
ee.emit("x"); ee.emit("x");
log("ee-count " + ee.listenerCount("x"));
const timers = require("timers");
const tp = require("timers/promises");
tp.setTimeout(150, "tp-value").then(v => log("timers/promises " + v));
(async () => { for await (const _ of tp.setInterval(170)) { log("tpi"); if (log.n = (log.n || 0) + 1, log.n == 2) break; } })();
