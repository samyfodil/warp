//go:build amd64 || arm64

package runtime

import (
	"strconv"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// The IC kernels (jitcore.HandGetIC, HandSetIC): a site of several shapes reads and writes through the
// ways past the template's way 0, and every change the shapes do not see still reads right.

func icResult(t *testing.T, src string, want float64) {
	t.Helper()
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	for _, native := range []bool{false, true} {
		v := shapeVM(t, src, native)
		got, err := v.getMember(v.GlobalThis().Ref(), "s")
		if err != nil {
			t.Fatal(err)
		}
		if got.Number() != want {
			t.Fatalf("native %v: s = %s, want %v", native, strconv.FormatFloat(got.Number(), 'f', -1, 64), want)
		}
	}
}

// Four shapes at one read and one write site, then a frozen receiver and a read-only entry, which the
// write way refuses.
func TestICStubPolymorphicFields(t *testing.T) {
	const src = `
		function mk(k, i) { var o = new Object(); for (var j = 0; j < k.length; j++) o[k[j]] = i; return o; }
		function rx(o) { return o.x; }
		function wx(o, v) { o.x = v; }
		var objs = [mk(["x"], 1), mk(["a", "x"], 2), mk(["a", "b", "x"], 3), mk(["a", "b", "c", "x"], 4)];
		// Calls through fs, and a bound the compiler does not know, keep one site per function.
		var fs = [rx, wx], n = objs.length, s = 0;
		for (var r = 0; r < 200; r++) for (var i = 0; i < n; i++) { fs[1](objs[i], r + i); s += fs[0](objs[i]); }
		Object.freeze(objs[1]); Object.defineProperty(objs[2], "x", {writable: false});
		for (var i = 0; i < n; i++) { fs[1](objs[i], 1000); s += fs[0](objs[i]); }
		s`
	icResult(t, src, 4*199*200/2+200*6+1000+200+201+1000)
}

// Methods on a class chain, depth one and two, several receiver shapes at one site, and an absent
// name; then each is replaced, shadowed, deleted, turned into an accessor and added.
func TestICStubPrototypeWays(t *testing.T) {
	const src = `
		class B { m() { return 1; } n() { return 2; } }
		class C extends B { m() { return 10; } }
		class D extends B { constructor() { super(); this.d = 0; } }
		class E extends D { constructor() { super(); this.e = 0; } }
		function call(o) { return o.m() + o.n() + (o.q === undefined ? 0 : o.q); }
		var objs = [new B(), new C(), new D(), new E()];
		var s = 0;
		function all() { var t = 0; for (var i = 0; i < objs.length; i++) t += call(objs[i]); return t; }
		for (var r = 0; r < 100; r++) s += all();
		B.prototype.n = function () { return 20; }; s += all();
		C.prototype.n = function () { return 30; }; s += all();
		delete C.prototype.m; s += all();
		Object.defineProperty(B.prototype, "n", {get() { return () => 40; }, configurable: true}); s += all();
		B.prototype.q = 100; s += all();
		objs[3].m = function () { return 1000; }; s += all();
		Object.defineProperty(D.prototype, "n", {value: function () { return 5000; }}); s += all();
		delete B.prototype.q; Object.prototype.q = 7; s += all();
		delete Object.prototype.q; s += all();
		s`
	// m: B 1, C 10, D 1, E 1; n: 2 each.
	v0 := 13 + 8.0
	v1 := 13 + 80.0
	v2 := 13 + 20*3 + 30.0
	v3 := 4 + 20*3 + 30.0
	v4 := 4 + 40*3 + 30.0
	v5 := v4 + 400
	v6 := v5 + 999
	// C keeps its own n; D and E take D.prototype's.
	v7 := (1.0 + 40) + (1 + 30) + (1 + 5000) + (1000 + 5000) + 400
	v8 := v7 - 400 + 28
	v9 := v7 - 400
	icResult(t, src, 100*v0+v1+v2+v3+v4+v5+v6+v7+v8+v9)
}

// A young object stored through a way past way 0 into an old receiver is kept: the store puts the
// receiver in the remembered set or misses to the kernel, and the sweep poisons what it frees. gc()
// makes the receivers old, and a minor collection follows each store. wx is called
// through an array so that its one site stores into every shape, not a spliced copy per call.
func TestICStubWriteBarrier(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetGenerationalForTest(true, true)()
	const src = `
		function mk(k) { var o = new Object(); for (var j = 0; j < k.length; j++) o[k[j]] = 0; return o; }
		function wx(o, i) { o.x = {i: i}; }
		var keys = [["x"], ["a", "x"], ["a", "b", "x"], ["a", "b", "c", "x"]];
		var os = []; for (var i = 0; i < 8; i++) os.push(mk(keys[i & 3]));
		var fs = [wx], n = os.length;
		for (var i = 0; i < n; i++) fs[0](os[i], 0);
		gc();
		var s = 0, minor = {type: "minor"};
		function clobber() { var a = 1, b = 2, c = 3, d = 4, e = 5, f = 6, g = 7, h = 8; return a+b+c+d+e+f+g+h; }
		for (var r = 0; r < 8; r++) {
			for (var i = 0; i < n; i++) fs[0](os[i], r * 8 + i);
			clobber(); gc(minor);
			for (var j = 0; j < 200; j++) { var junk = {i: -1}; }
			for (var i = 0; i < 8; i++) s += os[i].x.i === r * 8 + i ? 1 : 1000;
		}
		s`

	p := compileProgram(t, src)
	for _, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), append(boolOpt(native), WithExposeGC("gc"))...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		r, err := v.Run()
		if err != nil {
			t.Fatalf("native %v: %v", native, err)
		}
		if got := r.Number(); got != 64 {
			t.Fatalf("native %v: s = %v", native, got)
		}
	}
}
