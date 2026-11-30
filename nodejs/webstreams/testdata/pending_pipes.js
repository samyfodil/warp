// Pipes whose source never enqueues stay pending forever. Made in one synchronous loop, each stream's
// start reaction waits in the microtask queue and holds its pipe until the loop ends; made with the
// queue drained in between, a pending pipe nothing references is garbage like any other object.
const pipe = () => new ReadableStream({ pull(c) {} }).pipeThrough(new TransformStream({ transform(c, ctl) { ctl.enqueue(c); } }));
for (let i = 0; i < 3000; i++) pipe();
console.log("sync", 3000);
(async () => {
  for (let i = 0; i < 40000; i++) {
    pipe();
    await null;
  }
  console.log("drained", 40000);
})();
