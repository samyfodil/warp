// Measure V8 on the SAME shapes the gap map runs, on THIS box, right now. The gap map's V8 column
// is a hardcoded constant measured elsewhere, so any drift in warp's absolute speed shows up as a
// gap change with nothing controlling for it.
const shapes = JSON.parse(require('fs').readFileSync(process.argv[2], 'utf8'));
const R = 3000;    // xbenchR, same as cpuBlock
const BLOCKS = Number(process.env.ZZ_GAPMAP_BLOCKS || 24); // same min-of-N protocol as the warp leg
let sink = 0;
for (const [name, src] of shapes) {
  // Compile once into a function, exactly one execution of the IIFE per call.
  const f = new Function('return ' + src + ';');
  for (let i = 0; i < R; i++) sink += f();   // warm up / let V8 tier up
  let best = Infinity;
  for (let b = 0; b < BLOCKS; b++) {
    // CPU time, NOT wall: the warp leg is CLOCK_THREAD_CPUTIME_ID, so a wall-clock denominator
    // made the ratio CPU-over-wall, and contention then inflated ONLY the denominator -- which
    // pushes warp/V8 DOWN, i.e. a busy box flattered warp. process.cpuUsage() deltas are
    // microseconds; x1000 for ns. Fixed in e906e4d9, see the header of zz_gapmap_test.go.
    const c0 = process.cpuUsage();
    for (let i = 0; i < R; i++) sink += f();
    const c = process.cpuUsage(c0);
    const ns = (c.user + c.system) * 1000 / R;
    if (ns > 0 && ns < best) best = ns;
  }
  console.log(name + '\t' + best.toFixed(1));
}
if (sink === 12345678.9) console.log('unreachable');
