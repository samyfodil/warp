//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestIterToArrayKernel: an array pattern's rest over an array iterator in machine code
// (handIterToArray) gives what the bytecode tier gives, and node: objects, doubles, an empty rest, a
// rest after the iterator ran out, a long rest, an iterator stepped by hand before and after, and with
// GC stress. A hole, a typed array, a generator, a string and an accessor element hand off. The `want`
// is what node v26.0.0 prints; rests bounds the ITERTOARRAYs a case hands off (a full allocation buffer
// hands one off; -1: unbounded) in a run that does not collect. Each collection adds up to six: the one
// that finds it due, and those that find the swept blocks at hand too small for a rest of 99.
func TestIterToArrayKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		rests           int
	}{
		{"arrays", `var out = ""; function f(i) { let r = ""; const o = {i};
				const [a, ...r1] = [i, "s", o, null]; r += a + r1.length + typeof r1[1] + r1[2];
				const [x = 0, ...r2] = [1.5, 2.5, 3.5]; r2.push(9); r += x + r2.join("/");
				const [...r3] = []; r += r3.length;
				const [p, q, ...r4] = [1]; r += p + "" + q + r4.length;
				const big = []; for (let k = 0; k < 100; k++) big.push(k & 1 ? o : k);
				const [b0, ...br] = big; r += b0 + br.length + br[98] + typeof br[0];
				const it = [1, 2, 3][Symbol.iterator](); it.next(); const [f1, ...fr] = it; r += f1 + fr.join() + it.next().done;
				const it2 = [1][Symbol.iterator](); it2.next(); it2.next(); const [...er] = it2; r += er.length;
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);`,
			"302objectnull1.52.5/3.5/901undefined099[object Object]object23true0", 3},
		{"handed off", `var out = ""; function* gen() { yield 1; yield 2; yield 3; }
			function f(i) { let r = "";
				const [h, ...hr] = [1, , 3]; r += hr.length + "," + (0 in hr) + hr[0] + hr[1];
				const [t0, ...tr] = new Uint8Array([7, 8, 9]); r += t0 + tr.join();
				const [g0, ...gr] = gen(); r += g0 + gr.join();
				const [s0, ...sr] = "abc"; r += s0 + sr.join("");
				const acc = [1, 2, 3]; Object.defineProperty(acc, 2, {get() { return "got"; }}); const [a0, ...ar] = acc; r += a0 + ar.join();
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);`,
			"2,trueundefined378,912,3abc12,got", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			got, n, gcs := runCounted(t, c.src, bytecode.OpIterToArray)
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.rests >= 0 && n > c.rests+6*gcs && boundsHold() {
				t.Fatalf("%d ITERTOARRAYs handed off in %d collections, want at most %d", n, gcs, c.rests+6*gcs)
			}
			if got := runToOutStress(t, c.src); got != c.want {
				t.Fatalf("native under GC stress %q\nnode %q", got, c.want)
			}
		})
	}
}
