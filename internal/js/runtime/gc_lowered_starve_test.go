package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"testing"
)

// A lowered function that allocates in a loop must be able to COLLECT: collectAtExit collects at the
// service exits, where the inline bump allocator's overflow arm lands (SvcAlloc). The arena is far
// smaller than the loop's total allocation, so without the trigger this fails with "mem: allocation
// exceeds memory cap" on the lowered tiers.
func TestLoweredLoopCanCollect(t *testing.T) {
	const src = `var keep = 0;
	for (var i = 0; i < 40000; i = i + 1) { var o = {a: i, b: i}; keep = keep + o.a }
	keep`
	runStarveShape(t, src, 799980000)
}

// runStarveShape runs src on every tier in a 4MB arena.
func runStarveShape(t *testing.T, src string, want float64) {
	t.Helper()
	ast, err := parser.Parse("t.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
		t.Run(tc.name, func(t *testing.T) {
			v := New(mem.New(4<<20, 1<<19), tc.opts...)
			if e := v.LoadProgram(art); e != nil {
				t.Fatalf("LoadProgram: %v", e)
			}
			if e := v.InstallBuiltins(); e != nil {
				t.Fatalf("InstallBuiltins: %v", e)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v (the lowered tier could not collect)", err)
			}
			if got != value.Number(want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}

// A lowered loop that makes only CALLS to a callee whose argument binding allocates in Go (a rest
// array) must still reach a collection: the driver collects under pressure at a SOURCE call exit.
// (The emulator defers collection for its whole callee run and still starves; it is an oracle tier.)
func TestCallOnlyLoopCanCollect(t *testing.T) {
	// Locals, inside a function, so no global access sits in the loop: a script-level one that misses
	// its cache is a service exit, which collects on its own and would hide the starvation.
	const src = `(function(){ var o = { sum: function(a, ...r) { var t = a; for (var j = 0; j < r.length; j = j + 1) { t = t + r[j] } return t } };
	var s = 0;
	for (var i = 0; i < 40000; i = i + 1) { s = s + o.sum(i, 1, 2) }
	return s })()`
	p := compileProgram(t, src)
	for _, tc := range []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
		t.Run(tc.name, func(t *testing.T) {
			v := New(mem.New(4<<20, 1<<19), tc.opts...)
			if e := v.LoadProgram(p); e != nil {
				t.Fatalf("LoadProgram: %v", e)
			}
			if e := v.InstallBuiltins(); e != nil {
				t.Fatalf("InstallBuiltins: %v", e)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got != value.Number(800100000) {
				t.Fatalf("got %v, want 800100000", v.ToString(got))
			}
		})
	}
}

// TestCallExitRootsRegionOperands: a collection at a source call exit runs BEFORE the runtime reads
// the operand region, so an operand held nowhere else is rooted only by the exit map's region pair,
// which must take its kind from the region lane the runtime reads.
func TestCallExitRootsRegionOperands(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      float64
	}{
		{"fresh-arg", `(function(){ var h = { f: function(o){ return o.v } }; var s = 0;
			for (var i = 0; i < 200; i = i + 1) { s = s + h.f({ v: 7 }) } return s })()`, 1400},
		{"construct", `(function(){ class C { get x(){ return 7; } } var c = new C(); var s = 0;
			for (var i = 0; i < 50; i = i + 1) { s = s + c.x } return s })()`, 350},
		{"construct-method", `(function(){ class C { m(){ return 7; } } var c = new C(); return c.m() })()`, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			m := mem.New(1<<30, 1<<22)
			m.SetGCStress(true)
			v := New(m, WithNative())
			defer v.Close()
			if e := v.LoadProgram(p); e != nil {
				t.Fatalf("LoadProgram: %v", e)
			}
			if e := v.InstallBuiltins(); e != nil {
				t.Fatalf("InstallBuiltins: %v", e)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !v.lastRanNative {
				t.Fatal("did not run native")
			}
			if got != value.Number(tc.want) {
				t.Fatalf("got %v, want %v", v.ToString(got), tc.want)
			}
		})
	}
}

// TestExitMapKindStaysLive: the exit map names a kind register that plain liveness calls dead at
// the exit; unless liveness counts the map's registers as read (visa.ExitObserved), the kind is never
// spilled, its slot is stale and the fresh string is swept.
func TestExitMapKindStaysLive(t *testing.T) {
	const src = `(function(){ var s = ""; for (var i = 0; i < 200; i = i + 1) {
		var o = ({ p: "ab" + i }).p; s = s + o.length; s = o + s.length } return s.length })()`
	p := compileProgram(t, src)
	m := mem.New(1<<30, 1<<22)
	m.SetGCStress(true)
	v := New(m, WithNative())
	defer v.Close()
	if e := v.LoadProgram(p); e != nil {
		t.Fatalf("LoadProgram: %v", e)
	}
	if e := v.InstallBuiltins(); e != nil {
		t.Fatalf("InstallBuiltins: %v", e)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !v.lastRanNative {
		t.Fatal("did not run native")
	}
	if got != value.Number(6) {
		t.Fatalf("got %v, want 6", v.ToString(got))
	}
}
