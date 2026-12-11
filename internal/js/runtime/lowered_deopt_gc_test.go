package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// A native frame running a DEOPTED bytecode continuation must be walked as the bytecode frame it now
// is, not by the exit map of the site it has left.
//
// When a service or call exit throws, driveNative calls recoverThrow, which deopts the catching frame
// and runs the rest of that activation on the bytecode tier, BEFORE it pops the parked-exit registry
// entry for the crossing. For the whole continuation the registry still says "frame F is parked at
// exit site S", and a collection that lands there would walk F with S's ExitMap: the VISA registers
// live at a point F left, which says nothing about the bytecode registers the continuation uses.
// Everything the continuation built is unrooted, and one sweep takes it.
//
// Deterministic under mem.SetGCStress(true), native tier:
//
//	try { [].reduce(function(x,y){return x+y}) } catch(e){ r=e.constructor.name } r+"|"+[1,2].join("-")
//	  → "1-2"   (the caught constructor name was swept; want "TypeError|1-2")
//
// With a longer continuation the swept cell is handed out again underneath a live object. The
// host-activation charge raises a RangeError from a seam that could not throw before, so
// `try { String(deeplyNestedArray) } catch (e) { … }` reaches the same window (the second row).
//
// The fix (deoptFrame, lowered_try.go) is a walk decision: markRoots asks whether a frame is running a
// continuation before it consults the registry, and walks such a frame over its BYTECODE window, as
// the pushFrame-overflow deopt (which registers nothing) is already walked.
//
// ABLATION: with gc.go's consult of deoptFrame removed, the first two rows fail on native
// (`got "1-2", want "TypeError|1-2"` and `want "RangeError|1-2"`) while the bytecode and emulator rows
// and the no-throw control stay green.
func TestDeoptedContinuationIsWalkedAsBytecode(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// A host builtin throws, <main> catches, and the continuation both allocates and makes a host
		// call — the intervening host call is what forces a collection between building the
		// intermediate string and consuming it.
		{"deopt_continuation_keeps_its_values", `var r="no";
			try { [].reduce(function(x,y){return x+y}) } catch(e){ r=e.constructor.name } r+"|"+[1,2].join("-")`,
			"TypeError|1-2"},
		// The same window, entered through the RangeError the host-activation charge raises.
		// 2,400 levels overflows the 64KB budget this test uses (one charged inline join a level) long
		// before it is slow to build.
		{"overflow_continuation_keeps_its_values", `var a=[7]; for(var i=0;i<2400;i++) a=[a]; var r="no";
			try { String(a) } catch(e){ r=e.constructor.name } r+"|"+[1,2].join("-")`,
			"RangeError|1-2"},
		// CONTROL — same continuation shape, nothing thrown, so no deopt: it passes either way and a
		// blanket GC failure cannot masquerade as this bug.
		{"no_throw_control", `var r=String([9,9]); r+"|"+[1,2].join("-")`, "9,9|1-2"},
	} {
		for _, tier := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			for rep := 0; rep < 3; rep++ { // the loss is deterministic, but say so out loud
				if got := evalUnderGCStress(t, c.src, tier.opts...); got != c.want {
					t.Errorf("%s [%s] rep %d: got %q, want %q — a collection inside a deopted continuation "+
						"swept a value the program still holds", c.name, tier.name, rep, got, c.want)
					break
				}
			}
		}
	}
}

// evalUnderGCStress runs src with a collection forced at every safe point and a call-stack budget small
// enough (64KB) that a host recursion overflows in a few thousand levels rather than tens of thousands
// — this test wants the overflow, not the wait for it.
func evalUnderGCStress(t *testing.T, src string, opts ...Option) string {
	t.Helper()
	return evalWithStress(t, src, true, opts...)
}

// evalWithStress is evalUnderGCStress with the stress optional.
func evalWithStress(t *testing.T, src string, stress bool, opts ...Option) string {
	t.Helper()
	ast, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	m := mem.New(1<<26, 1<<16)
	m.SetGCStress(stress)
	v := New(m, opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		return "<threw> " + err.Error()
	}
	if !got.IsString() {
		return "<not a string> " + got.String()
	}
	return v.strContentBE(got.Ref())
}
