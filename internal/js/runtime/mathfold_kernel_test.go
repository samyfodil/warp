//go:build arm64 || amd64

package runtime

import "testing"

// TestMathFoldKernel: the folds of Math.min, max, floor, ceil, trunc, abs, sqrt and round, of
// Number.isFinite and isNaN and of unary + run in machine code as the calls they guard, a Number's
// unary + inline: none hands off over Numbers, and each answers as node does for -0, NaN, strings,
// objects coerced in order, a patched Math.floor called with this Math, and a BigInt's TypeError. The
// wants are what node v23.11.1 prints.
func TestMathFoldKernel(t *testing.T) {
	for _, c := range []struct {
		src, want string
		quiet     bool
	}{
		{`var out = ""; let s = 0;
for (let i = 0; i < 3000; i++) { const x = i * 0.37 - 400;
  s += Math.min(x, 7) + Math.max(x, -3) + Math.floor(x) + Math.ceil(x) + Math.trunc(x) + Math.abs(x) + Math.sqrt(i) + Math.round(x) + +x + (Number.isFinite(x) ? 1 : 0) + (Number.isNaN(x) ? 1 : 0); }
out = s.toFixed(6);`, "3806195.518248", true},
		{`var out = ""; const r = []; const log = [];
const o = { valueOf() { log.push("o"); return 4; } }, p = { valueOf() { log.push("p"); return -2; } };
for (let i = 0; i < 3000; i++) {
  if (i === 2990) { const f = Math.floor; Math.floor = function (x) { return this === Math ? "patched" : "wrong"; }; r.push(Math.floor(1.5)); Math.floor = f; }
  if (i < 2999) continue;
  r.push(1 / Math.min(0, -0), 1 / Math.max(-0, 0), Math.max(o, p), Math.min("3", "12"), Math.min(NaN, 1), Math.max(undefined, 1),
    1 / Math.round(-0.5), Math.round(2.5), Math.round(-2.5), 1 / Math.floor(-0), Math.ceil(-0.5), Math.trunc("-7.9"), Math.abs("-3"), Math.sqrt(-1), Math.abs(-Infinity),
    Number.isFinite("5"), Number.isFinite(Infinity), Number.isNaN("x"), Number.isNaN(NaN),
    +"  12 ", +true, +null, +undefined, +[], +[5], +o, +"0x10", 1 / +"-0");
  try { +1n; } catch (e) { r.push(e.constructor.name); }
}
out = r.join() + "|" + log.join("");`, "patched,-Infinity,Infinity,4,3,NaN,NaN,-Infinity,3,-2,-Infinity,0,-7,3,NaN,Infinity,false,false,false,true,12,1,0,NaN,0,5,4,16,-Infinity,TypeError|opo", false},
	} {
		if got := runToOut(t, c.src, false); got != c.want {
			t.Fatalf("bytecode %q\nnode %q", got, c.want)
		}
		got, census := runCensused(t, c.src)
		if got != c.want {
			t.Fatalf("baseline %q\nnode %q", got, c.want)
		}
		if !c.quiet {
			continue
		}
		for _, op := range []string{"MATHMIN", "MATHMAX", "MATHFLOOR", "MATHCEIL", "MATHTRUNC", "MATHABS", "MATHSQRT", "MATHROUND", "ISFINITE", "ISNAN", "TONUM"} {
			if n := census[op]; n > 0 {
				t.Errorf("%d %s handed off, want none", n, op)
			}
		}
	}
}
