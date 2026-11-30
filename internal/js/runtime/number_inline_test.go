//go:build arm64 || amd64

package runtime

import "testing"

// TestNumberArithmeticInMachineCode: + - * /, ++ and --, and < <= > >= as values and as the fused
// conditions of loops and ifs, which run inline for two Numbers, answer in machine code what the
// bytecode tier answers: through ±0 results, NaN made from Numbers (stored canonical, as the kernel
// stores it, which the bits of a Float64Array show), the infinities, operands aliasing the result,
// and every other kind, which takes the kernel or the bytecode tier.
func TestNumberArithmeticInMachineCode(t *testing.T) {
	checkTemplates(t, `
"use strict";
const show = v => typeof v === "number" && Object.is(v, -0) ? "-0" : String(v);
const f64 = new Float64Array(1), u32 = new Uint32Array(f64.buffer);
const bits = v => { f64[0] = v; return u32[1].toString(16) + ":" + u32[0].toString(16); };
function ops(a, b) { return [a + b, a - b, a * b, a / b, a < b, a <= b, a > b, a >= b]; }
function incs(a) { let x = a, y = a; x++; y--; let z = a; z = z + 1; return [x, y, ++z, --z, z++, z]; }
function alias(a, b) { a = a + b; b = b * a; a = a - a; b = b / b; return [a, b]; }
function jumps(a, b) { let n = 0; if (a < b) n += 1; if (a <= b) n += 2; if (a > b) n += 4; if (a >= b) n += 8; if (!(a < b)) n += 16; return n; }
function loops(n) { let s = 0; for (let i = 0; i < n; i++) s = s + i * 0.5; for (let j = n; j > 0; j--) s = s - 1; let k = 0; while (k <= n) k += 3; while (k >= 0) k -= 7; return s + k; }
function probe() {
  const out = [];
  const nums = [0, -0, 1, -1, 0.5, 3, NaN, Infinity, -Infinity, 1e308, -1e308, 2147483647, -2147483648];
  for (const a of nums) for (const b of nums) out.push(ops(a, b).map(show).join(","), alias(a, b).map(show).join(","), jumps(a, b));
  for (const a of nums) out.push(incs(a).map(show).join(","));
  const odd = ["1", "", "x", true, false, null, undefined, {}, [], [2], { valueOf() { return 7; } }, 3n, -0n];
  for (const a of odd) for (const b of [1, "2", 2n, a]) {
    let r;
    try { r = ops(a, b).map(show).join(",") + "/" + jumps(a, b); } catch (e) { r = e.constructor.name; }
    out.push(r);
  }
  for (const a of odd) { try { out.push(incs(a).map(show).join(",")); } catch (e) { out.push(e.constructor.name); } }
  u32[0] = 1; u32[1] = 0x7ff81234;
  const nan = f64[0], inf = Infinity, zero = 0;
  out.push(bits(nan + 1), bits(nan * 2), bits(inf - inf), bits(zero / zero), bits(inf * zero), incs(nan).map(bits).join());
  out.push(loops(100), loops(0), loops(7.5));
  return out.join("|");
}
probe`)
}
