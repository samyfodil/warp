package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A HOST (Go builtin) activation must charge the shared mem call stack, like every other activation.
// Stringifying a deeply nested ACYCLIC array walks hostArrayJoin -> toStringErr -> ordinaryToPrimitive
// -> Call -> hostArrayToString -> Call -> hostArrayJoin once per level, all in GO frames; the join
// cycle guard does not bound it, so without a charge the recursion dies with an uncatchable Go
// `fatal error: stack overflow` where node answers with a catchable RangeError.
//
// The mechanism is hostActivationSlots (func.go), charged at BOTH host-invocation seams: callHost for
// the bytecode dispatch, Call for Go re-entrancy and for the native/emulator tiers. Charging one seam
// only would give a different recursion ceiling per tier.
//
// ABLATE AGAINST THIS TEST FIRST: it observes the missing charge directly, one line per tier (the
// table below has to reach the ceiling to say anything, and no row goes to the 200,000 depth that
// would take the test binary down).
//
// The probe measures the DIFFERENCE between $stack invoked directly and as Array.from's map
// callback, which is one PURE-GO hop apart: the one hop enterHostActivation charges, at both seams at
// once. (Function.prototype.call is no such hop from native code, which forwards it to its callee.) The exact byte count is asserted because the SIZE is its own decision:
// sizing by argument count would make `Math.max.apply(null, arrayOf100000)` overflow one call deep.
// Both samples come from the same shape, so TestHostChargeKeepsTheRecursionCeiling, not this test,
// fails when the charge's condition is dropped.
func TestHostActivationChargesTheCallStack(t *testing.T) {
	// mem.FrameHeaderSize + hostActivationSlots*mem.SlotSize with the 2 written out, so that ablating
	// func.go still COMPILES and reports a failure instead of a build error.
	want := int(mem.FrameHeaderSize) + 2*int(mem.SlotSize)
	for _, tc := range []struct {
		name string
		opts []Option
	}{
		{"bytecode", nil},
		{"native", []Option{WithNative()}},
	} {
		got, _ := stackProbe(t, `$stack(0); Array.from([1], $stack);`, tc.opts...)
		if got[0] < 0 || got[1] < 0 {
			t.Fatalf("%s: $stack was not reached (samples %v) — the probe never ran", tc.name, got)
		}
		if got[1]-got[0] != want {
			t.Errorf("%s: one host activation charged %d bytes of call stack (direct %d, re-entrant %d), "+
				"want %d; a Go builtin is an activation and must PushFrame, or a host→host recursion "+
				"with no JS frame in the cycle is bounded by nothing but the goroutine stack",
				tc.name, got[1]-got[0], got[0], got[1], want)
		}
	}
}

// TestDeepHostRecursionIsACatchableRangeError: recursion that lives entirely in host builtins
// terminates the PROGRAM with a catchable RangeError, never the PROCESS. The nesting is built
// ITERATIVELY so only the host recursion is under test. The NEGATIVE rows are what a careless charge
// breaks: the frame must be POPPED on the normal and abrupt paths, an ordinary shallow nesting must
// still render, and a host frame must not be sized by the argument count (the apply row passes
// 100,000 arguments).
func TestDeepHostRecursionIsACatchableRangeError(t *testing.T) {
	// deep is far past any budget these tests use; shallow is far below it. Both are innermost [7], so a
	// completed render is the string "7" and cannot be confused with the empty string a cycle produces.
	const deep = `var a = [7]; for (var i = 0; i < 20000; i++) a = [a];`
	const shallow = `var a = [7]; for (var i = 0; i < 200; i++) a = [a];`
	for _, c := range []struct{ name, src, want string }{
		// Every route into the join recursion. They differ in which builtin opens the cycle, and all of
		// them ended in the same Go fatal error.
		{"String_of_a_deeply_nested_array", deep + `var r = "no";
			try { r = "len=" + String(a).length; } catch (e) { r = e.constructor.name; } r`, "RangeError"},
		{"join_with_a_separator", deep + `var r = "no";
			try { r = "len=" + a.join("-").length; } catch (e) { r = e.constructor.name; } r`, "RangeError"},
		{"toLocaleString", deep + `var r = "no";
			try { r = "len=" + a.toLocaleString().length; } catch (e) { r = e.constructor.name; } r`, "RangeError"},
		{"implicit_ToPrimitive", deep + `var r = "no";
			try { r = "len=" + ("" + a).length; } catch (e) { r = e.constructor.name; } r`, "RangeError"},
		{"nested_one_level_deeper", deep + `var r = "no";
			try { r = "len=" + [a].join(",").length; } catch (e) { r = e.constructor.name; } r`, "RangeError"},
		{"generic_join_call", deep + `var r = "no";
			try { r = "len=" + Array.prototype.join.call(a, ",").length; } catch (e) { r = e.constructor.name; } r`, "RangeError"},
		// Catchable means the program keeps running and unwinds properly — the whole point of charging a
		// budget instead of dying. A Go fatal error runs neither of these.
		{"the_program_continues_afterwards", deep + `var r = "no";
			try { String(a); } catch (e) { r = e.constructor.name; } r + "|" + [1, 2].join("-")`, "RangeError|1-2"},
		{"finally_still_runs", deep + `var r = "no", f = "no";
			try { String(a); } catch (e) { r = e.constructor.name; } finally { f = "fin"; } r + "|" + f`, "RangeError|fin"},

		// NEGATIVE — an ordinary nesting is unaffected by the charge.
		{"a_shallow_nesting_still_renders", shallow + `String(a)`, "7"},
		{"a_shallow_nesting_toLocaleString", shallow + `a.toLocaleString()`, "7"},
		{"an_ordinary_join_is_unaffected", `[1, 2, 3].join("-")`, "1-2-3"},
		// NEGATIVE — the frame must be popped, or a bounded loop of builtin calls walks off the budget.
		// The second row pops on the ABRUPT path: reduce of an empty array with no initial value throws.
		{"a_bounded_loop_of_builtin_calls_does_not_accumulate",
			`var s = 0; for (var i = 0; i < 50000; i++) s += Math.max(i, 1); "" + s`, "1249975001"},
		{"a_throwing_builtin_pops_its_frame_too",
			`var c = 0;
			 for (var i = 0; i < 20000; i++) {
			   try { [].reduce(function (x, y) { return x + y; }); } catch (e) { c++; }
			 }
			 "" + c`, "20000"},
		// NEGATIVE — the re-entrancy seam is popped as well: 20k trips through Call into a JS toString.
		{"a_bounded_loop_through_the_reentrancy_seam",
			`var n = 0; var o = { toString: function () { n++; return "x"; } };
			 var s = ""; for (var i = 0; i < 20000; i++) s = "" + o; s + n`, "x20000"},
		// NEGATIVE — the frame is sized fixed, not by argc: 100,000 arguments is one activation, and node
		// and bun both compute the max.
		{"apply_with_100k_arguments_is_still_one_activation",
			`var arr = []; for (var i = 0; i < 100000; i++) arr.push(i);
			 var r = "no";
			 try { r = "max=" + Math.max.apply(null, arr); } catch (e) { r = e.constructor.name; } r`, "max=99999"},
		// NEGATIVE — wave 1's cycle guard is a separate mechanism and still answers the cyclic case with
		// the empty contribution rather than an overflow (TestArrayJoinCycleStack owns that family).
		{"a_cycle_is_still_guarded_not_overflowed", `var a = [1]; a[1] = a; String(a)`, "1,"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{
			{"bytecode", nil},
			{"native", []Option{WithNative()}},
		} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
