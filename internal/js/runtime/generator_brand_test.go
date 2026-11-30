package runtime

import "testing"

// Generator.prototype.next/return/throw perform GeneratorValidate, whose first step is
// RequireInternalSlot(generator, [[GeneratorState]]) (27.5.3.2). An AsyncGenerator object has
// [[AsyncGeneratorState]] instead, so passing one as the receiver is a TypeError. An async generator
// REUSES the sync generator's suspended-frame cell (asyncgen.go), so genCellOf must spell the brand
// out (the frame's function is a generator that is NOT async).
//
// Ablation: revert genCellOf's brand check in generator.go; the reject rows return "nothrow:..." and
// the body-must-not-start row returns "ran".
func TestGeneratorPrototypeBrandRejectsAsyncGenerators(t *testing.T) {
	const prelude = `async function* ag() { yield 1; }
		function* g() { yield 1; }
		var GP = Object.getPrototypeOf(Object.getPrototypeOf(g()));
		`
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"next rejects async generator",
			prelude + `var r; try { r = "nothrow:" + JSON.stringify(GP.next.call(ag())); } catch (e) { r = e.constructor.name; } r`,
			"TypeError"},
		{"return rejects async generator",
			prelude + `var r; try { r = "nothrow:" + JSON.stringify(GP.return.call(ag(), 5)); } catch (e) { r = e.constructor.name; } r`,
			"TypeError"},
		{"throw rejects async generator",
			prelude + `var r; try { r = "nothrow:" + JSON.stringify(GP.throw.call(ag(), 5)); } catch (e) { r = e.constructor.name; } r`,
			"TypeError"},
		// The receiver is rejected BEFORE anything resumes, so the async generator stays untouched and
		// a second call is the same TypeError, not a corrupted iterator result.
		{"twice on the same async generator",
			prelude + `var a = ag(); var r = "";
			 try { GP.next.call(a); } catch (e) { r += e.constructor.name; }
			 try { GP.next.call(a); } catch (e) { r += "/" + e.constructor.name; } r`,
			"TypeError/TypeError"},
		{"async generator body does not start",
			`var log = ""; async function* ag() { log += "ran"; yield 1; }
			 function* g() { yield 1; }
			 var GP = Object.getPrototypeOf(Object.getPrototypeOf(g()));
			 try { GP.next.call(ag()); } catch (e) {} log === "" ? "untouched" : log`,
			"untouched"},
		{"async generator method on a class",
			`class C { async *m() { yield 1; } }
			 function* g() { yield 1; }
			 var GP = Object.getPrototypeOf(Object.getPrototypeOf(g()));
			 var r; try { r = "nothrow"; GP.next.call(new C().m()); } catch (e) { r = e.constructor.name; } r`,
			"TypeError"},

		// NEGATIVE rows: sync generators must keep working through the same entry points, and the
		// non-generator rejection must stay.
		{"sync generator through the prototype method",
			prelude + `JSON.stringify(GP.next.call(g()))`,
			`{"value":1,"done":false}`},
		{"sync generator return through the prototype method",
			prelude + `JSON.stringify(GP.return.call(g(), 5))`,
			`{"value":5,"done":true}`},
		{"sync generator drives to completion",
			`function* g() { yield 1; yield 2; }
			 var it = g(); var r = "";
			 for (var i = 0; i < 3; i++) { var s = it.next(); r += s.value + ":" + s.done + ";"; } r`,
			"1:false;2:false;undefined:true;"},
		{"generator method on a class",
			`class C { *m() { yield 7; } } String(new C().m().next().value)`,
			"7"},
		{"for-of over a generator",
			`function* g() { yield 1; yield 2; } var r = ""; for (const v of g()) { r += v; } r`,
			"12"},
		{"yield* delegation",
			`function* inner() { yield 1; yield 2; } function* outer() { yield* inner(); yield 3; }
			 var r = ""; for (const v of outer()) { r += v; } r`,
			"123"},
		{"plain object receiver still a TypeError",
			prelude + `var r; try { r = "nothrow"; GP.next.call({}); } catch (e) { r = e.constructor.name; } r`,
			"TypeError"},
		{"async generator still usable through its own prototype",
			`async function* ag() { yield 1; } typeof ag().next().then`,
			"function"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runBuiltinsStr(t, tc.src); got != tc.want {
				t.Errorf("run(%q) = %q, want %q", tc.src, got, tc.want)
			}
		})
	}
}
