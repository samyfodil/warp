package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// JSON.stringify's nesting recursion must charge the call stack, like every other recursion the engine
// can perform.
//
// SerializeJSONObject → SerializeJSONProperty → SerializeJSONObject recurses in Go for a nested plain
// object with no vm.Call, so the host-activation charge (hostActivationSlots) never sees these levels.
// The [[Stack]] check of 25.5.2.4 catches a cycle and nothing else, so an acyclic 200,000-deep nest
// recurses in Go frames until, with a large enough arena, the Go runtime dies with an uncatchable
// `fatal error: stack overflow`. The mechanism is the pushFrame charge in jsonStringifier.enter.
//
// The ceiling is engine-specific, so the rows use a depth where the two oracles agree: at 200,000 node
// 23.11 and bun 1.3.13 both answer RangeError; at 20,000 they disagree, so no row sits there.
//
// Ablate: drop the pushFrame/PopFrame pair from enter/leave and the three deep rows fail on all three
// tiers.
func TestJSONStringifyDepthIsACatchableRangeError(t *testing.T) {
	const deepObj = `var o = 1; for (var i = 0; i < 200000; i++) o = {x: o};`
	const deepArr = `var o = 1; for (var i = 0; i < 200000; i++) o = [o];`
	const shallow = `var o = 1; for (var i = 0; i < 200; i++) o = {x: o};`
	for _, c := range []struct{ name, src, want string }{
		{"a_deeply_nested_object", deepObj + `var r = "no";
			try { r = "len=" + JSON.stringify(o).length; } catch (e) { r = e.constructor.name; } r`, "RangeError"},
		{"a_deeply_nested_array", deepArr + `var r = "no";
			try { r = "len=" + JSON.stringify(o).length; } catch (e) { r = e.constructor.name; } r`, "RangeError"},
		// Catchable: the program keeps running and can stringify again afterwards, which a Go fatal
		// error cannot do and which also proves the abandoned levels' frames were reclaimed.
		{"the_program_continues_afterwards", deepObj + `var r = "no";
			try { JSON.stringify(o); } catch (e) { r = e.constructor.name; }
			r + "|" + JSON.stringify({a: 1})`, `RangeError|{"a":1}`},

		// NEGATIVE — an ordinary nesting is unaffected.
		{"a_shallow_nesting_still_serializes", shallow + `JSON.stringify(o).length + "|" + JSON.stringify({a: 1, b: [2, 3]})`,
			`1201|{"a":1,"b":[2,3]}`},
		// NEGATIVE — the [[Stack]] check is unchanged and still runs FIRST: a cycle is the spec's
		// TypeError, at any depth, not the stack limit's RangeError.
		{"a_cycle_is_still_a_TypeError", `var a = [1]; a[1] = a; var r = "no";
			try { JSON.stringify(a); } catch (e) { r = e.constructor.name; } r`, "TypeError"},
		{"a_deep_cycle_is_still_a_TypeError",
			`var o = {}; var t = o;
			 for (var i = 0; i < 200; i++) { t.x = {}; t = t.x; }
			 t.x = o;
			 var r = "no";
			 try { JSON.stringify(o); } catch (e) { r = e.constructor.name; } r`, "TypeError"},
		// NEGATIVE — the frames must be reclaimed on the ABRUPT path too. leave() is not deferred, so
		// a throwing toJSON abandons the levels it was inside; 20,000 trips would walk off the budget
		// if the enclosing host activation's PopFrame did not reclaim everything above it.
		{"a_throwing_toJSON_does_not_leak_frames",
			`var c = 0;
			 var bad = {a: {toJSON: function () { throw new TypeError("x"); }}};
			 for (var i = 0; i < 20000; i++) {
			   try { JSON.stringify(bad); } catch (e) { c++; }
			 }
			 "" + c`, "20000"},
		// NEGATIVE — and on the normal path: 20,000 ordinary stringify calls in a bounded loop.
		{"a_bounded_loop_of_stringify_calls_does_not_accumulate",
			`var n = 0; var o = {a: 1, b: [2, {c: 3}]};
			 for (var i = 0; i < 20000; i++) n += JSON.stringify(o).length;
			 "" + n`, "460000"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{
			{"bytecode", nil},
			{"native", []Option{WithNative()}},
		} {
			if got := evalStrBigArena(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}

// evalStrBigArena is evalStrTier with an arena big enough to BUILD a 200,000-deep structure (the 16MB
// one exhausts first, which would report an engine error and hide the property under test) and the
// same deliberately small call-stack budget.
func evalStrBigArena(t *testing.T, src string, opts ...Option) string {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	v := New(mem.New(1<<26, 1<<17), opts...)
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
	if got.IsString() {
		return v.strContentBE(got.Ref())
	}
	return got.String()
}
