package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

const incrementalProgram = `
var keep = [];
for (let i = 0; i < 2000; i++) keep.push({i, next: null, s: "s" + i});
const m = new Map(), w = new WeakMap();
function* gen(n) { const acc = []; for (let i = 0; i < n; i++) { acc.push({i}); yield acc.length; } return acc; }
const g = gen(500);
let sum = 0;
for (let round = 0; round < 40; round++) {
	for (let i = 0; i < keep.length; i++) {
		const o = keep[(i * 7 + round) % keep.length];
		o.next = {round, i, arr: [i, round, "x" + i]};
		if (i % 50 === 0) m.set("k" + i, o.next);
		if (i % 30 === 0) w.set(o, {v: i});
	}
	const r = g.next();
	if (!r.done) sum += r.value;
	const read = (() => { const c = {round}; return () => c.round; })();
	sum += read();
}
let check = 0;
for (const o of keep) check += o.next.arr[0] + o.next.arr[2].length + (w.has(o) ? w.get(o).v : 0);
for (const [, v] of m) check += v.i;
String(check + sum);
`

// A program that rewires a graph, runs a generator and closures and fills a Map and a WeakMap while
// incremental marks step through its heap keeps what it reaches: every final pause is checked
// (verifyMarking), the sweep poisons what it frees, and the result is a one-pause collector's. In
// generational mode minor collections run between the marks, checked too.
//
// Ablate: make heap.Tracer.EndStep leave the cells Mark marked young (skip MarkOld) — a store into
// an object's extension block a step scanned is not remembered, and the check fails.
func TestIncrementalMarking(t *testing.T) {
	run := func(v *VM) string {
		t.Helper()
		defer v.Close()
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.EvalScript(incrementalProgram)
		if err != nil {
			t.Fatal(err)
		}
		return v.ToString(got)
	}
	want := run(New(mem.New(64<<20, 1<<20)))

	defer SetIncrementalForTest(true, true, 512)()
	defer mem.SetMarkPacingForTest(2<<10, 0)()
	defer mem.SetYoungBudgetForTest(256 << 10)()
	for _, gen := range []bool{false, true} {
		restore := SetGenerationalForTest(gen, gen)
		v := New(mem.New(64<<20, 1<<20))
		got := run(v)
		restore()
		if got != want {
			t.Fatalf("gen %v: incremental marking: %s, want %s", gen, got, want)
		}
		t.Logf("gen %v: %d marks, %d steps", gen, v.incMarks, v.incSteps)
		if v.incMarks == 0 || v.incSteps < 10*v.incMarks {
			t.Fatalf("gen %v: %d incremental marks in %d steps: the program did not mark in steps", gen, v.incMarks, v.incSteps)
		}
	}
}
