package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// valueDisp is a shape way's displacement of direct entry i's value in an object cell.
func valueDisp(i int) uint32 {
	return uint32(mem.CellHeaderSize + value.ObjEntriesOff + i*value.PropEntrySize + value.PropValueOff)
}

// fieldWay is the handler of a field way (value.ICLoadField) to direct entry i's value.
func fieldWay(i int) uint32 { return valueDisp(i)<<value.ICHandlerShift | value.ICLoadField }

// siteEntry is the base of the n-th property site's own inline cache entry (GETPROP and SETPROP in
// order) of the function named fn, its fields past a cell header from there.
func (vm *VM) siteEntry(t *testing.T, fn string, n int) uint32 {
	t.Helper()
	for _, m := range vm.modules {
		for fi, table := range m.siteCells {
			if table != 0 && m.art.Funcs[fi].Name == fn {
				return table + uint32(n*value.ICEntrySize)
			}
		}
	}
	t.Fatalf("no site table for %s", fn)
	return 0
}

// callGlobal calls the global function fn with args and returns its Number result.
func (vm *VM) callGlobal(t *testing.T, fn string, args ...value.Value) float64 {
	t.Helper()
	f, err := vm.getMember(vm.GlobalThis().Ref(), fn)
	if err != nil {
		t.Fatal(err)
	}
	r, err := vm.Call(f, value.Undefined, args)
	if err != nil {
		t.Fatal(err)
	}
	return r.Number()
}

// TestShapeTemplateRead: in baseline code with shapes on, GETPROP's template reads a shaped receiver
// through its site's shape ways (each the displacement of the value in the cell) before the own-index
// probe. A way turned to another entry of its layout reads that entry: for b only the template's
// probe does, since the own-index probe ahead of the kernel's would find b's name where it is.
func TestShapeTemplateRead(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	v := shapeVM(t, `
		function mk(i) { var o = new Object(); o.y = i + 100; o.x = i; return o; }
		function mk2(i) { var o = new Object(); o.z = 0; o.y = i + 200; o.x = i; return o; }
		function rx(o) { return o.x; }
		var a = mk(1), b = mk2(2);
	`, true)
	a, err := v.getMember(v.GlobalThis().Ref(), "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := v.getMember(v.GlobalThis().Ref(), "b")
	if err != nil {
		t.Fatal(err)
	}
	// Called from Go, which the compiler's inlining of rx into a caller does not reach.
	for range 20 {
		if got := v.callGlobal(t, "rx", a) + v.callGlobal(t, "rx", b); got != 3 {
			t.Fatalf("rx(a) + rx(b) = %v, want 3", got)
		}
	}
	e := v.siteEntry(t, "rx", 0)
	sa, sb := v.globalShape(t, "a"), v.globalShape(t, "b")
	if sa == 0 || sb == 0 || sa == sb {
		t.Fatalf("shapes a %#x b %#x", sa, sb)
	}
	ways := map[uint32]int{}
	for w := range value.ICWays {
		ways[v.readU32(e, value.ICWayShapeOff+w*value.ICWaySize)] = value.ICWayShapeOff + w*value.ICWaySize
	}
	wa, oka := ways[sa]
	wb, okb := ways[sb]
	if !oka || !okb || v.readU32(e, wa+4) != fieldWay(1) || v.readU32(e, wb+4) != fieldWay(2) {
		t.Fatalf("ways %v: want a's shape at entry 1's value, b's at entry 2's", ways)
	}
	v.writeU32(e, wa+4, fieldWay(0))
	v.writeU32(e, wb+4, fieldWay(1))
	if got := v.callGlobal(t, "rx", a); got != 101 {
		t.Errorf("rx(a) through a way at a's entry 0 = %v, want 101 (the shape probe did not run)", got)
	}
	if got := v.callGlobal(t, "rx", b); got != 202 {
		t.Errorf("rx(b) through the second way at b's entry 1 = %v, want 202", got)
	}
}

// TestShapeTemplateWrite: in baseline code with shapes on, SETPROP's template writes a shaped
// receiver's writable entry through its site's shape ways, which the SETPROP kernel fills. A way turned
// to another entry of its layout takes the write there, which the kernel (refilling the way) would not.
// Reference values go in only where no barrier is owed: under a collection at every allocation exit,
// objects tenured between their births and the writes keep what they were given.
func TestShapeTemplateWrite(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	v := shapeVM(t, `
		function mk(i) { var o = new Object(); o.y = i + 100; o.x = i; return o; }
		function mk2(i) { var o = new Object(); o.z = 0; o.y = i + 200; o.x = i; return o; }
		function wx(o, v) { o.x = v; }
		var a = mk(1), b = mk2(2), keep = [], bad = 0;
		for (var i = 0; i < 200; i++) keep.push(i % 2 ? mk(i) : mk2(i));
		for (var r = 0; r < 3; r++) for (var i = 0; i < keep.length; i++) wx(keep[i], {v: i + r});
		for (var i = 0; i < keep.length; i++) if (keep[i].x.v !== i + 2) bad++;
		Object.freeze(keep[0]); wx(keep[0], 5); if (keep[0].x.v !== 2) bad++;
	`, true)
	if bad := v.globalNumber(t, "bad"); bad != 0 {
		t.Fatalf("%v objects lost a reference written into them", bad)
	}
	g := v.GlobalThis().Ref()
	a, err := v.getMember(g, "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := v.getMember(g, "b")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		v.callGlobal(t, "wx", a, value.Number(float64(i)))
		v.callGlobal(t, "wx", b, value.Number(float64(i)))
	}
	e := v.siteEntry(t, "wx", 0)
	sa, sb := v.globalShape(t, "a"), v.globalShape(t, "b")
	ways := map[uint32]int{}
	for w := range value.ICWays {
		ways[v.readU32(e, value.ICWayShapeOff+w*value.ICWaySize)] = value.ICWayShapeOff + w*value.ICWaySize
	}
	wa, oka := ways[sa]
	wb, okb := ways[sb]
	if !oka || !okb || v.readU32(e, wa+4) != fieldWay(1) || v.readU32(e, wb+4) != fieldWay(2) {
		t.Fatalf("ways %v: want a's shape at entry 1's value, b's at entry 2's", ways)
	}
	v.writeU32(e, wa+4, fieldWay(0))
	v.writeU32(e, wb+4, fieldWay(1))
	v.callGlobal(t, "wx", a, value.Number(7))
	v.callGlobal(t, "wx", b, value.Number(8))
	for _, c := range []struct {
		o    value.Value
		k    string
		want float64
	}{{a, "y", 7}, {a, "x", 19}, {b, "y", 8}, {b, "x", 19}} {
		got, err := v.getMember(c.o.Ref(), c.k)
		if err != nil {
			t.Fatal(err)
		}
		if got.Number() != c.want {
			t.Errorf("%s = %v, want %v (the shaped write did not run)", c.k, got, c.want)
		}
	}
}

// TestShapeLiteralBirthsNative: object literals born in baseline code (with shapes on, LitBirth's copy
// of the template image and LitStore's in-place range values) read the same as the bytecode tier's,
// under a collection at every allocation exit with the layout checker on: nested literals, more keys
// than a plain cell holds, calls and allocations inside a range, methods, appends after the range.
func TestShapeLiteralBirthsNative(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
	function f(i, s) { return {a: 1, b: i, c: "x", d: s, e: {n: i}}; }
	function g(i) { var k = f(i, "s" + i); return {p: k, q: [i], r: k.b + 1, t: i * 2, u: null, v: undefined, w: true, x: 1.5, y: i, z: i}; }
	function h(i) { return {m() { return i; }, n: i}; }
	function mk() { var z = []; for (var j = 0; j < 10; j++) z.push({j: j, k: "v" + j}); return z; }
	function cl(i) { return {a: i, b: mk(), c: {i: i}, d: i + 0.5}; }
	function ap(i) { var o = {x: i, y: i}; o.z = i; o.w = {i: i}; return o; }
	var out = [];
	for (var i = 0; i < 40; i++) {
		var o = g(i), c = cl(i), a = ap(i);
		out.push(o.p.a + o.p.b + o.p.c + o.p.d + o.p.e.n + o.r + o.t + o.y + o.z + o.q[0] + Object.keys(o).join() +
			h(i).m() + c.b.length + c.b[9].k + c.c.i + c.d + a.x + a.y + a.z + a.w.i + JSON.stringify(f(i, "q")) +
			(Object.getPrototypeOf(o) === Object.prototype));
	}
	var s = out.join("|");
	`
	var want string
	for _, native := range []bool{false, true} {
		v := shapeVM(t, src, native)
		got, err := v.getMember(v.GlobalThis().Ref(), "s")
		if err != nil {
			t.Fatal(err)
		}
		s, err := v.DescriptiveString(got)
		if err != nil {
			t.Fatal(err)
		}
		if !native {
			want = s
		} else if s != want {
			t.Fatalf("native %.200q\nbytecode %.200q", s, want)
		}
	}
}

// globalNumber is the Number global name holds.
func (vm *VM) globalNumber(t *testing.T, name string) float64 {
	t.Helper()
	x, err := vm.getMember(vm.GlobalThis().Ref(), name)
	if err != nil {
		t.Fatal(err)
	}
	return x.Number()
}
