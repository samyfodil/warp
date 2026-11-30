package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestStackOverflowIsACatchableRangeError: call-stack exhaustion must reach JS as a thrown RangeError that
// ordinary try/catch/finally sees, not as an engine error that aborts the program. node and bun both report
// `RangeError: Maximum call stack size exceeded` and keep running; every row was checked against both.
//
// mem.ErrStackOverflow is a plain Go sentinel that must be wrapped into a *ThrownError so the exception
// machinery sees it. The mechanism is throwStackOverflow (func.go), which every activation's failed
// mem.PushFrame goes through (vm.pushFrame, or the native driver's callee push directly), plus the two in-loop call arms (dispatch's OpCall in vm.go and the native driver's callee push)
// routing the failure into their handler walk (catch / recoverThrow). Missing the routing is invisible to a
// test that only inspects Run's error: the throw still comes out, it just bypasses every in-program handler.
//
// Ablate: make throwStackOverflow return mem.PushFrame's error unchanged; every row fails with "run: mem: call
// stack exceeds stack limit". Ablate the routing alone (drop the catch(ferr) arm in dispatch's OpCall) and
// the table still fails while uncaught_overflow_still_matches_the_sentinel keeps passing.
func TestStackOverflowIsACatchableRangeError(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// Direct self-recursion, mutual recursion, recursion through a builtin callback, and a self-recursive toString.
		{"direct_recursion",
			`function f(){ return f(); } var e = "none";
			 try { f(); } catch (err) { e = err.constructor.name; } e`, "RangeError"},
		{"mutual_recursion",
			`function a(){ return b(); } function b(){ return a(); } var e = "none";
			 try { a(); } catch (err) { e = err.constructor.name; } e`, "RangeError"},
		{"through_a_builtin_callback",
			`function f(n){ return [n].map(f)[0]; } var e = "none";
			 try { f(1); } catch (err) { e = err.constructor.name; } e`, "RangeError"},
		{"self_recursive_toString",
			`var o = { toString: function(){ return "" + o; } }; var e = "none";
			 try { "" + o; } catch (err) { e = err.constructor.name; } e`, "RangeError"},
		// A `finally` is what a Go-level error silences most quietly: no catch anywhere, and cleanup never runs.
		{"finally_runs",
			`function f(){ return f(); } var ran = false;
			 try { try { f(); } finally { ran = true; } } catch (e) {} String(ran)`, "true"},
		{"is_a_real_RangeError_instance",
			`function f(){ return f(); } var e = "no";
			 try { f(); } catch (err) { e = String(err instanceof RangeError); } e`, "true"},
		{"carries_a_message",
			`function f(){ return f(); } var e = "none";
			 try { f(); } catch (err) { e = typeof err.message; } e`, "string"},
		{"rethrow_keeps_its_identity",
			`function f(){ return f(); } var e = "no";
			 try { try { f(); } catch (err) { throw err; } } catch (err2) { e = err2.constructor.name; } e`,
			"RangeError"},
		// The engine must be usable after the catch: catchThrow's unwind reclaims the abandoned frames.
		{"engine_still_runs_afterwards",
			`function f(){ return f(); } try { f(); } catch (e) {} String(1 + 1)`, "2"},
		{"catchable_repeatedly",
			`function f(){ return f(); } var n = 0;
			 for (var i = 0; i < 3; i++) { try { f(); } catch (e) { n++; } } String(n)`, "3"},
		// NEGATIVE rows. Deep-but-finite recursion must still complete; 200 is well inside evalStr's 128 KiB stack budget.
		{"finite_recursion_unaffected",
			`function d(n){ if (n < 1) return 0; return d(n - 1) + 1; } String(d(200))`, "200"},
		{"a_plain_throw_is_not_a_RangeError",
			`var e = "none"; try { null.x; } catch (err) { e = err.constructor.name; } e`, "TypeError"},
		{"an_explicit_throw_still_propagates",
			`var e = "none"; try { throw new SyntaxError("x"); } catch (err) { e = err.constructor.name; } e`,
			"SyntaxError"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestUncaughtStackOverflowStillMatchesTheSentinel: an overflow no JS handler catches must still come out of
// Run as something a Go caller recognises as the stack limit.
//
// The RangeError is a *ThrownError, a different type from the mem.ErrStackOverflow that the tier gates and
// mem's budget tests match on, so the ThrownError carries the sentinel as its Cause and errors.Is finds it
// through Unwrap.
//
// Ablate: drop ThrownError.Unwrap; errors.Is goes false here and in emu_stack_budget_test.go.
func TestUncaughtStackOverflowStillMatchesTheSentinel(t *testing.T) {
	p := compileProgram(t, `function f(n){ return f(n + 1); } f(0);`)
	v := New(mem.New(1<<22, 1<<17), testTierOpts()...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	_, err := v.Run()
	if !errors.Is(err, mem.ErrStackOverflow) {
		t.Fatalf("errors.Is(err, mem.ErrStackOverflow) = false, err = %v", err)
	}
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("errors.As(err, *ThrownError) = false, err = %v — an uncaught overflow must surface as a JS throw", err)
	}
	name, gerr := v.GetProperty(te.Value, "constructor")
	if gerr != nil {
		t.Fatalf("constructor: %v", gerr)
	}
	nv, gerr := v.GetProperty(name, "name")
	if gerr != nil {
		t.Fatalf("constructor.name: %v", gerr)
	}
	if got, _ := v.StringContent(nv); got != "RangeError" {
		t.Fatalf("thrown value is a %s, want RangeError", got)
	}
}
