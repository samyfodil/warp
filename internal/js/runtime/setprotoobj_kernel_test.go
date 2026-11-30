//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runCensused runs src on baseline code with a handoff census, answering its global out and the
// census.
func runCensused(t *testing.T, src string) (string, map[string]int) {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		return "THROW: " + err.Error(), v.HandoffCensus()
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	return v.ToString(value.Value(out)), v.HandoffCensus()
}

// TestSetProtoObjKernel: an object literal's __proto__: v sets its prototype in machine code
// (handSetProtoObj) as node does: an object, a function or an array as it is, null as null,
// anything else ignored, no own property made, and the computed ["__proto__"] a plain property. The
// want is what node v26.0.0 prints.
func TestSetProtoObjKernel(t *testing.T) {
	src := `var out = ""; function f(p) { return {__proto__: p, a: 1}; }
const base = {x: 7}; let s = 0;
for (let i = 0; i < 3000; i++) { s += f(base).x + ({b: 2, __proto__: base, c: 3}).x; }
const n = f(null), fn = function () {}; fn.y = 3; const g = f(fn), q = f(5), u = f(undefined), st = f("s");
const ar = []; const h = f(ar);
out = [s, Object.getPrototypeOf(n) === null, n.a, g.y, Object.getPrototypeOf(g) === fn, Object.getPrototypeOf(q) === Object.prototype,
	Object.getPrototypeOf(u) === Object.prototype, Object.getPrototypeOf(st) === Object.prototype, "x" in f(base), Object.keys(f(base)).join(),
	Array.isArray(h), h.push === ar.push, ({"__proto__": base}).x, ({["__proto__"]: base}).x, Object.keys({["__proto__"]: 1}).join()].join();
`
	const want = "42000,true,1,3,true,true,true,true,true,a,false,true,7,,__proto__"
	if got := runToOut(t, src, false); got != want {
		t.Fatalf("bytecode %q\nnode %q", got, want)
	}
	got, census := runCensused(t, src)
	if got != want {
		t.Fatalf("baseline %q\nnode %q", got, want)
	}
	if n := census["SETPROTOOBJ"]; n != 0 {
		t.Fatalf("%d SETPROTOOBJ handed off, want none", n)
	}
}
