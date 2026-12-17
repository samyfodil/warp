package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestKernelsResumeAfterPoll runs typed array kernels that write as they go with the interrupt word
// set and no interrupt to raise: every poll past the first chunk makes the run again, which must
// resume where the one before stopped (a run started over would poll at the same step forever, or
// write twice). The run of a kernel from machine code is TestJSCoreLongLoopDeclinesFromMachineCode's.
func TestKernelsResumeAfterPoll(t *testing.T) {
	vm := New(mem.New(256<<20, 1<<18), WithShapes())
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	const n = 5<<16 + 3
	setup := `var n = ` + itoa(n) + `
function pat(k) { var t = new Uint8Array(n); for (var i = 0; i < n; i++) t[i] = (i * 7 + k) & 255; return t }
var a = pat(1), b = new Uint8Array(n), c = pat(2), d = pat(3), e = new Uint16Array(n), src = pat(4)
var cs = c.subarray(0, n - 1), ds = d.subarray(1)
var f = new Float64Array(n), h = new Int32Array(n), g
for (var i = 0; i < n; i++) { f[i] = (i * 7919) % 1000003 / 3 - 1e5; h[i] = (i * 7919) % 1000003 - 5e5 }
var p = [], q = [], s = [], u = [], w = [], ws = [], x, ra = [], rh = []
for (var i = 0; i < n; i++) { p.push(i); q.push(i); s.push(i + 0.5); u.push(i); w.push(i); ws.push("s" + i); ra.push(i); if (i % 3) rh[i] = i }
rh.length = n`
	if _, err := vm.EvalScript(setup); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, run, check string }{
		{"reverse", `a.reverse()`, `a.every((v, i) => v === ((n - 1 - i) * 7 + 1 & 255))`},
		{"set", `b.set(src)`, `b.every((v, i) => v === (i * 7 + 4 & 255))`},
		{"set overlapping up", `c.set(cs, 1)`, `c.every((v, i) => v === ((i === 0 ? 0 : i - 1) * 7 + 2 & 255))`},
		{"set overlapping down", `d.set(ds)`, `d.every((v, i) => v === ((i === n - 1 ? i : i + 1) * 7 + 3 & 255))`},
		{"set converting", `e.set(src)`, `e.every((v, i) => v === (i * 7 + 4 & 255))`},
		{"sort", `f.sort()`, `f.every((v, i) => i === 0 || f[i - 1] <= v)`},
		{"toSorted", `g = h.toSorted()`, `g.every((v, i) => i === 0 || g[i - 1] <= v) && h.every((v, i) => v === (i * 7919) % 1000003 - 5e5)`},
		{"array copyWithin overlapping up", `p.copyWithin(1, 0)`, `p.every((v, i) => v === (i === 0 ? 0 : i - 1))`},
		{"array copyWithin down", `q.copyWithin(0, 1)`, `q.every((v, i) => v === (i === n - 1 ? i : i + 1))`},
		{"array copyWithin doubles", `s.copyWithin(3, 0, n - 5)`, `s.every((v, i) => v === (i < 3 || i >= n - 2 ? i : i - 3) + 0.5)`},
		{"array unshift", `u.unshift(-1, -2)`, `u.length === n + 2 && u.every((v, i) => v === (i < 2 ? -1 - i : i - 2))`},
		{"array shift", `x = w.shift()`, `x === 0 && w.length === n - 1 && w.every((v, i) => v === i + 1)`},
		{"array shift strings", `x = ws.shift()`, `x === "s0" && ws.length === n - 1 && ws.every((v, i) => v === "s" + (i + 1)) && !(n - 1 in ws)`},
		{"array reverse", `ra.reverse()`, `ra.every((v, i) => v === n - 1 - i)`},
		{"array reverse holey", `rh.reverse()`, `(function () {
  for (var i = 0; i < n; i++) { var j = n - 1 - i; if ((i in rh) !== (j % 3 !== 0) || (i in rh && rh[i] !== j)) return false }
  return rh.length === n })()`},
	} {
		fn, err := vm.EvalScript("(function () { return " + c.run + " })")
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		vm.mem.WriteUint32(mem.HdrInterrupt, 1)
		go func() {
			_, err := vm.Call(fn, fn, nil)
			done <- err
		}()
		select {
		case err := <-done:
			vm.mem.WriteUint32(mem.HdrInterrupt, 0)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: still running: a run made again after a poll does not resume", c.name)
		}
		ok, err := vm.EvalScript(c.check)
		if err != nil || ok != value.True {
			t.Errorf("%s: wrong elements (%v, %v)", c.name, ok, err)
		}
	}
}
