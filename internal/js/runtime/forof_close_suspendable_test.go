package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// TestForOfIteratorCloseInSuspendableFrame: a sync `for...of` inside a generator / async function /
// async generator must run IteratorClose on an abrupt exit, exactly as it does in an ordinary
// function. The compiler once gated the whole close machinery on `!fc.suspendable`, so `it.return()`
// was never called for break / labeled break / return / throw out of such a loop, on all three
// tiers. node 23.11 and bun 1.3 agree on every row below.
//
// Each iterable logs "x" per next() and "R" per return(); `want` is what both oracles print.
//
// Ablate: restore `closeSync := !n.Await && !fc.suspendable` (compiler.go) — every row whose want
// contains "R" fails, and the four control rows (no close expected) keep passing.
func TestForOfIteratorCloseInSuspendableFrame(t *testing.T) {
	// mk() builds an iterable that records the protocol calls made against it.
	const mkIter = `function mk(){ var log=""; var it={};
	  it[Symbol.iterator]=function(){ var i=0; return {
	    next: function(){ log+="x"; return i++ < 3 ? {done:false,value:i} : {done:true,value:undefined} },
	    "return": function(){ log+="R"; return {} } } };
	  return { it: it, get: function(){ return log }, add: function(s){ log+=s } } }
	`
	cases := []struct{ name, body, want string }{
		{"ctl_plain_fn_break", `var m=mk(); (function(){ for (var v of m.it) break; m.add("z") })(); return m.get()`, "xRz"},
		{"ctl_continue_no_close", `var m=mk(); function* g(){ for (var v of m.it) continue; m.add("z") } g().next(); return m.get()`, "xxxxz"},
		{"ctl_exhaust_no_close", `var m=mk(); function* g(){ for (var v of m.it) {} m.add("z") } g().next(); return m.get()`, "xxxxz"},

		{"gen_break", `var m=mk(); function* g(){ for (var v of m.it) break; m.add("z") } g().next(); return m.get()`, "xRz"},
		{"gen_labeled_break", `var m=mk(); function* g(){ L: { for (var v of m.it) break L } m.add("z") } g().next(); return m.get()`, "xRz"},
		{"gen_labeled_break_outer_loop", `var m=mk(); function* g(){ L: for (var q=0;q<1;q++){ for (var v of m.it) break L } m.add("z") } g().next(); return m.get()`, "xRz"},
		{"gen_return", `var m=mk(); function* g(){ for (var v of m.it) return "r" } g().next(); m.add("z"); return m.get()`, "xRz"},
		{"gen_throw", `var m=mk(); function* g(){ for (var v of m.it) throw new Error("boom") } try { g().next() } catch(e){ m.add("c") } m.add("z"); return m.get()`, "xRcz"},
		{"gen_yield_then_break", `var m=mk(); function* g(){ for (var v of m.it){ yield v; break } m.add("z") } var i=g(); i.next(); i.next(); return m.get()`, "xRz"},
		// The finally runs BEFORE the close: the iterator-close handler sits under the body's handlers.
		{"gen_break_from_try_finally", `var m=mk(); function* g(){ for (var v of m.it){ try { break } finally { m.add("f") } } m.add("z") } g().next(); return m.get()`, "xfRz"},
		{"gen_nested_forof_break_outer", `var m=mk(); var n=mk(); function* g(){ L: for (var a of m.it){ for (var b of n.it) break L } m.add("z") } g().next(); return m.get()+"/"+n.get()`, "xRz/xR"},
		{"gen_nested_two_forof_return", `var m=mk(); var n=mk(); function* g(){ for (var a of m.it){ for (var b of n.it){ return 1 } } } g().next(); return m.get()+"/"+n.get()`, "xR/xR"},
		{"gen_forof_let_closure_break", `var m=mk(); var fs=[]; function* g(){ for (let v of m.it){ fs.push(function(){ return v }); break } m.add("z"+fs[0]()) } g().next(); return m.get()`, "xRz1"},
		{"gen_forof_over_generator_break", `var log=""; function* src(){ try { log+="a"; yield 1; log+="b"; yield 2 } finally { log+="F" } } function* g(){ for (var v of src()) break; log+="z" } g().next(); return log`, "aFz"},
		{"gen_outer_gen_forof_break", `var m=mk(); function* g(){ for (var v of m.it) break; m.add("z") } function* h(){ yield* g() } h().next(); return m.get()`, "xRz"},
		{"gen_yieldstar_in_forof_break", `var m=mk(); function* inner(){ yield 1 } function* g(){ for (var v of m.it){ yield* inner(); break } m.add("z") } var i=g(); i.next(); i.next(); return m.get()`, "xRz"},

		{"asyncfn_break", `var m=mk(); async function a(){ for (var v of m.it) break; m.add("z") } a(); return m.get()`, "xRz"},
		{"asyncfn_return", `var m=mk(); async function a(){ for (var v of m.it) return 1 } a(); m.add("z"); return m.get()`, "xRz"},
		{"asyncgen_break", `var m=mk(); async function* a(){ for (var v of m.it) break; m.add("z") } a().next(); return m.get()`, "xRz"},

		// The loop is parked at a `yield` INSIDE the body with the close handler live, and the unwind
		// is driven from OUTSIDE by the outer generator's own return()/throw().
		{"gen_return_method_closes_inner", `var m=mk(); function* g(){ for (var v of m.it){ yield v } m.add("z") } var i=g(); i.next(); i.return(9); return m.get()`, "xR"},
		{"gen_throw_method_closes_inner", `var m=mk(); function* g(){ for (var v of m.it){ yield v } m.add("z") } var i=g(); i.next(); try { i.throw(new Error("t")) } catch(e){ m.add("c") } return m.get()`, "xRc"},
		{"gen_return_method_body_finally", `var m=mk(); function* g(){ for (var v of m.it){ try { yield v } finally { m.add("f") } } m.add("z") } var i=g(); i.next(); i.return(9); return m.get()`, "xfR"},
	}
	tiers := []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}}
	for _, c := range cases {
		src := "(function(){ " + mkIter + c.body + " })()"
		for _, tr := range tiers {
			if got := evalStrTier(t, src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}

// evalStrTier is evalStrGCStress without the stress and with a tier selection: the completion value
// as a Go string, or "<threw> …".
func evalStrTier(t *testing.T, src string, opts ...Option) string {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	m := mem.New(1<<24, 1<<17)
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
	if got.IsString() {
		return v.strContentBE(got.Ref())
	}
	return got.String()
}
