//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestSpareHandlers: a generator or async activation whose own code has no try, calling a function that
// has one, pushes its handler on a spare stack in machine code, where it used to hand off to make a
// stack of its own for every activation. The spares are given back by an activation that parks or ends
// with no handler live: through nested resumes inside a try, a throw out of a callee's try, a
// generator closed through its finally, and async functions awaiting inside and outside a try, the
// bytecode tier's answers, with and without GC stress. handoffs counts the PUSHHANDLERs that hand off,
// the first push of each distinct stack in use at once among them.
func TestSpareHandlers(t *testing.T) {
	const lib = `var out = [];
function t(i) { try { if (i % 7 == 0) throw i; return i; } catch (e) { return -e; } finally { out.push("f" + i); } }
function th(i) { try { throw i; } finally { out.push("th" + i); } }
`
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"generator", `function* g(n) { for (var i = 0; i < n; i++) yield t(i); }
			var r = 0; for (var k = 0; k < 30; k++) for (var v of g(9)) r += v; out = [r];`, 2},
		{"async", `async function a(i) { await 0; return t(i) + t(i + 1); }
			var r = 0; for (var k = 0; k < 30; k++) a(k).then(function (v) { r += v; }); Promise.resolve().then(function () { out = [r]; });`, 1},
		{"async first segment", `async function a(i) { var x = t(i); await x; return x; }
			var r = 0; for (var k = 0; k < 30; k++) a(k).then(function (v) { r += v; }); Promise.resolve().then(function () { Promise.resolve().then(function () { out = [r]; }); });`, 1},
		{"nested resume inside a try", `function* inner(n) { for (var i = 0; i < n; i++) yield t(i); }
			function* outer() { var it = inner(5); try { var x; while (!(x = it.next()).done) yield x.value + t(1); } finally { out.push("outer-f"); } }
			function* plain() { var it = inner(4); var x; while (!(x = it.next()).done) yield t(x.value); }
			var r = 0; for (var k = 0; k < 20; k++) { for (var v of outer()) r += v; for (var v of plain()) r += v; } out.push(r);`, 2},
		{"throw out of a callee", `function* g() { yield 1; th(2); yield 3; }
			var s = ""; for (var k = 0; k < 10; k++) { try { for (var v of g()) s += v; } catch (e) { s += "c" + e; } } out.push(s);
			function* h() { try { yield 1; yield 2; } finally { t(3); out.push("hfin"); } }
			for (var k = 0; k < 10; k++) { var it = h(); it.next(); it.return(5); } out.push(t(14));`, 2},
		{"generator throw and return", `function* g() { try { yield t(1); yield t(2); } catch (e) { yield "caught" + e; } finally { out.push("gf"); t(3); } }
			var s = ""; for (var k = 0; k < 10; k++) { var it = g(); s += it.next().value; s += it.throw("x").value; s += it.next().done; it = g(); it.next(); s += it.return(9).value; } out.push(s);`, 0},
		{"async try", `async function a(i) { try { await i; t(i); await 0; throw new Error("e" + i); } catch (e) { await 0; return e.message + t(i); } finally { t(i + 1); } }
			async function b(i) { await 0; try { await th2(i); } catch (e) { return "b" + e; } }
			async function th2(i) { await 0; th(i); }
			var r = []; for (var k = 0; k < 12; k++) { a(k).then(function (v) { r.push(v); }); b(k).then(function (v) { r.push(v); }); }
			Promise.resolve().then(function () { return 0; }).then(function () { return 0; }).then(function () { return 0; }).then(function () { return 0; }).then(function () { return 0; }).then(function () { out.push(r.join()); });`, 1},
		{"async awaiting a generator", `function* g(i) { yield t(i); yield t(i + 1); }
			async function a(i) { var s = 0; for (var v of g(i)) { await v; s += v; } return s; }
			var r = 0; for (var k = 0; k < 20; k++) a(k).then(function (v) { r += v; });
			Promise.resolve().then(function () { return 0; }).then(function () { return 0; }).then(function () { return 0; }).then(function () { out.push(r); });`, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := lib + c.src
			want := drainVM(t, src, false, false)
			wantOut, err := want.EvalScript(`out.join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			for _, stress := range []bool{false, true} {
				n := 0
				ZZBaselineStepHook = func(op bytecode.Op) {
					if op == bytecode.OpPushHandler {
						n++
					}
				}
				v := drainVM(t, src, true, stress)
				ZZBaselineStepHook = nil
				got, err := v.EvalScript(`out.join("|")`)
				if err != nil {
					t.Fatal(err)
				}
				if v.ToString(got) != want.ToString(wantOut) {
					t.Fatalf("stress=%v native %q, bytecode %q", stress, v.ToString(got), want.ToString(wantOut))
				}
				t.Logf("stress=%v: %d handoffs", stress, n)
				if !stress && n > c.handoffs {
					t.Fatalf("%d handoffs, want at most %d", n, c.handoffs)
				}
			}
		})
	}
}
