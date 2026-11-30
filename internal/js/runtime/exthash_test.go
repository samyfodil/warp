//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestHashIndexInFirstExtensionCell: an object past the hash threshold keeps its property index in its
// first extension cell (value.ExtHashOff), the shape word (value.ObjShapeOff) stays 0, and reads,
// writes, `in`, prototype walks, deletes (tombstones, then compaction) and re-adds answer in machine
// code what the bytecode tier answers.
func TestHashIndexInFirstExtensionCell(t *testing.T) {
	const src = `function big(n, p) { const o = p ? Object.create(p) : {}; for (let i = 0; i < n; i++) o["k" + i] = i; return o; }
		var b = big(40), proto = big(36), child = big(3, proto), out = [];
		function rd(o, k) { return o[k]; } function wr(o, k, v) { o[k] = v; } function has(o, k) { return k in o; }
		for (let r = 0; r < 3; r++) {
			out.push(rd(b, "k5"), rd(b, "k39"), rd(b, "nope"), rd(child, "k30"), rd(child, "k1"), has(b, "k20"), has(child, "k35"), has(b, "zz"));
			wr(b, "k7", r * 100); wr(b, "new" + r, r); out.push(b.k7, b["new" + r], b.k38);
			for (let i = 0; i < 25; i++) delete b["k" + i]; out.push(Object.keys(b).length, rd(b, "k30"), rd(b, "k3"));
			for (let i = 0; i < 25; i++) b["k" + i] = -i; out.push(Object.keys(b).join().length, rd(b, "k3"));
			out.push(b instanceof Object, child instanceof Object);
		}
		var g = big(50); out = out.join();`
	p := compileProgram(t, src)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
	v := New(mem.New(1<<24, 1<<18), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	g, err := v.getMember(v.GlobalThis().Ref(), "g")
	if err != nil {
		t.Fatal(err)
	}
	obj := value.Value(g).Ref()
	ext := v.readU32(obj, value.ObjNextOff)
	if ext == 0 || v.readU32(ext, value.ExtHashOff) == 0 || v.heap.HashRef(obj) != v.readU32(ext, value.ExtHashOff) {
		t.Fatalf("index not in the first extension cell: ext %d hash %d", ext, v.heap.HashRef(obj))
	}
}

// TestLayoutCheckerHoldsUnderStress: with a collection at every allocation exit and the layout checker
// walking the heap at each one, objects grown past the hash threshold, deleted from (tombstones, then
// compaction), re-added to and rebuilt keep H1-H4 and S1-S5 on both tiers; and the checker catches each
// clause broken by hand.
func TestLayoutCheckerHoldsUnderStress(t *testing.T) {
	defer SetLayoutCheckForTest(true)()
	const src = `function big(n) { const o = {}; for (let i = 0; i < n; i++) o["k" + i] = i; return o; }
		var keep = [], s = 0;
		for (let r = 0; r < 3; r++) { const b = big(45); for (let i = 0; i < 30; i++) delete b["k" + i]; for (let i = 0; i < 30; i++) b["x" + i] = i;
			keep.push(b); s += Object.keys(b).length; }
		var g = big(60); for (const k in g) s += g[k]; s`
	p := compileProgram(t, src)
	for _, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.mem.SetGCStress(true)
		before := layoutChecks
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		if layoutChecks == before {
			t.Fatalf("native %v: the checker never ran", native)
		}
	}
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(compileProgram(t, `var o = {}; for (let i = 0; i < 40; i++) o["p" + i] = i;`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	o, err := v.getMember(v.GlobalThis().Ref(), "o")
	if err != nil {
		t.Fatal(err)
	}
	obj := value.Value(o).Ref()
	first := v.readU32(obj, value.ObjNextOff)
	second := v.readU32(first, value.ExtNextOff)
	hashRef := v.heap.HashRef(obj)
	for _, c := range []struct {
		clause      string
		break_, fix func()
	}{
		{"S1", func() { v.writeU32(obj, value.ObjShapeOff, hashRef) }, func() { v.writeU32(obj, value.ObjShapeOff, 0) }},
		{"H3", func() { v.writeU32(second, value.ExtHashOff, hashRef) }, func() { v.writeU32(second, value.ExtHashOff, 0) }},
		{"H2", func() { v.heap.SetHashRef(obj, 0) }, func() { v.heap.SetHashRef(obj, hashRef) }},
		{"H1", func() { v.heap.SetHashRef(obj, second) }, func() { v.heap.SetHashRef(obj, hashRef) }},
	} {
		c.break_()
		func() {
			defer func() {
				f, ok := recover().(layoutFault)
				if !ok || f.Clause != c.clause {
					t.Errorf("broken %s: got %v", c.clause, f)
				}
			}()
			v.checkLayouts()
		}()
		c.fix()
	}
	v.checkLayouts()
}
