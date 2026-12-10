package runtime

import (
	"strconv"
	"strings"
	"testing"
)

// TestColdPartsMapToTheirInstruction: a template's slow path, its cold part, is linked after the rest
// of its function's code (baseline.Linker.placeIsland), and goes on from there to the instruction after
// it: its result reaches the slot and the next instruction, and a throw on it the try that covers it,
// on both tiers. cmd/warp's TestColdPartsStackLines covers a getter called from the cold part.
func TestColdPartsMapToTheirInstruction(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"a_getter_that_throws_is_caught_by_the_try_around_the_read",
			`var n = 0; var o = {get x() { if (++n > 3) throw new Error("boom"); return n }};
			 function f(o) { try { return o.x } catch (e) { return "caught " + e.message } }
			 var r = []; for (var i = 0; i < 6; i++) r.push(f(o)); r.join()`, "1,2,3,caught boom,caught boom,caught boom"},
		{"a_try_that_ends_before_the_read_does_not_catch_it",
			`var n = 0; var o = {get x() { if (++n > 3) throw new Error("boom"); return n }};
			 function f(o) { var r = "none"; try { r = "in" } catch (e) { r = "wrong" } return r + o.x }
			 var r = []; for (var i = 0; i < 5; i++) try { r.push(f(o)) } catch (e) { r.push("outer " + e.message) } r.join()`,
			"in1,in2,in3,outer boom,outer boom"},
		{"a_global_getter_that_throws_is_caught",
			`var n = 0; Object.defineProperty(globalThis, "g", {get() { if (++n > 3) throw new Error("g"); return n }, configurable: true});
			 function f() { try { return g } catch (e) { return "caught " + e.message } }
			 var r = []; for (var i = 0; i < 5; i++) r.push(f()); r.join()`, "1,2,3,caught g,caught g"},
		{"the_stack_names_the_line_of_the_property_read",
			`var o = {get x() { return new Error().stack.split("\n")[2] }};
			 function f(o) {
			   return o.x
			 }
			 var r = []; for (var i = 0; i < 5; i++) r.push(/:(\d+):/.exec(f(o))[1]); r.join()`, "3,3,3,3,3"},
		{"the_stack_names_the_line_of_the_global_read",
			`Object.defineProperty(globalThis, "h", {get() { return new Error().stack.split("\n")[2] }, configurable: true});
			 function f() {
			   return h
			 }
			 var r = []; for (var i = 0; i < 5; i++) r.push(/:(\d+):/.exec(f())[1]); r.join()`, "3,3,3,3,3"},
		{"a_getters_result_reaches_the_next_instruction",
			`var o = {get x() { return 41 }};
			 function f(o) { var y = o.x; return y + 1 }
			 f(o) + "," + f(o)`, "42,42"},
		{"an_inherited_property",
			`var o = Object.create({x: 5}); function f(o) { return o.x * 2 } f(o)`, "10"},
		{"a_box_read_in_its_dead_zone_throws_into_the_try",
			`function f() { var r; try { r = v } catch (e) { r = e.constructor.name } let v = 2; (() => v); return r }
			 f()`, "ReferenceError"},
		{"arithmetic_on_other_kinds_goes_through_the_kernel_and_on",
			`function f(a, b) { var s = a + b; return s + "|" } function g(a) { var x = a; x++; return x * 2 }
			 function h(a, b) { return (a | b) + (~a) } function k(a, b) { var q = a / b; return q }
			 f("x", 1) + f(1, 2) + g("5") + "|" + h("6", 1) + "|" + String(k(0, 0)) + "|" + (-k("4", 2))`, "x1|3|12|0|NaN|-2"},
		{"a_comparison_with_a_constant_on_other_kinds",
			`function f(a) { return a === undefined } function g(a) { if (a !== 1) return "n"; return "y" }
			 [f(undefined), f(null), f(0n), g(1), g(1n), g("1")].join()`, "true,false,false,y,n,n"},
		{"a_condition_of_another_kind_than_boolean",
			`function f(x) { if (x) return "t"; return "f" } function g(x) { return (x || "-") === "-" ? "f" : "t" }
			 var vs = [undefined, null, {}, 0, NaN, 1.5, "", "a", 0n, 1n, true, false, () => 1, -0];
			 var r = []; for (var i = 0; i < 3; i++) r.push(vs.map(f).join(""), vs.map(g).join("")); r.join()`,
			"fftfftftfttftf,fftfftftfttftf,fftfftftfttftf,fftfftftfttftf,fftfftftfttftf,fftfftftfttftf"},
		{"a_box_store_the_barrier_needs",
			`function f() { let v = 1; const g = () => v; for (var i = 0; i < 3; i++) v = {a: i}; return g().a } f()`, "2"},
		{"an_upvalue_read_in_its_dead_zone_throws_into_the_callers_try",
			`function f() { function g() { return v } var r; try { r = g() } catch (e) { r = e.constructor.name } let v = 1; return r + g() }
			 f()`, "ReferenceError1"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}

// TestColdPartsInIslandsBetweenInstructions: a function whose code runs past islandSpan has its cold
// parts in islands between its instructions, each behind a jump over it, as well as after the rest.
// Run 300 reads, half of them of a getter that names the line it is read on, the slow paths in every
// island: the code falls through each island's jump, every getter's return maps to its read's line,
// and a throw from the last read's cold part reaches the try around it.
func TestColdPartsInIslandsBetweenInstructions(t *testing.T) {
	var b strings.Builder
	b.WriteString(`var n = 0, at = []; var o = {a: 1, get b() { n++; at.push(/:(\d+):/.exec(new Error().stack.split("\n")[2])[1]); return 0.5 }};` + "\n")
	b.WriteString("function f(o) {\n  var s = 0\n")
	var lines []string
	for i := range 150 {
		b.WriteString("  s += o.a\n  s += o.b\n")
		lines = append(lines, strconv.Itoa(5+2*i))
	}
	b.WriteString("  try { s += o.c.d } catch (e) { s += 1000 }\n  return s\n}\n")
	b.WriteString(`var r; for (var i = 0; i < 4; i++) { at = []; r = f(o) } r + ":" + n + ":" + at.join()`)
	want := "1225:600:" + strings.Join(lines, ",")
	for _, tr := range []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}, {"jit", []Option{WithJIT()}}} {
		if got := evalStrTier(t, b.String(), tr.opts...); got != want {
			t.Errorf("[%s]: got %q, want %q", tr.name, got, want)
		}
	}
}
