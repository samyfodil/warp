//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestGenNextEvalInPlace: next(v) on a generator whose function machine code does not resume (a
// direct eval in its body) is made by Go in place from handCall's host arm (handGenNextHost), as for
// any host function, and gives what the bytecode tier gives, not a handoff per step.
func TestGenNextEvalInPlace(t *testing.T) {
	const src = `function* g(n) { eval("var k = 2"); let s = 0; for (let i = 0; i < n; i++) s += yield i * k; return s; }
		var out = "";
		for (let r = 0; r < 4; r++) {
			const it = g(300); let x = it.next(), t = 0;
			while (!x.done) { t += x.value; x = it.next(1); }
			out += t + ":" + x.value + ";";
		}
		const bad = g(1); bad.next(); try { bad.next.call({}); } catch (e) { out += e.constructor.name; }
		out`
	p := compileProgram(t, src)
	want := runGetPropProgram(t, p, false)
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	r, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if got := v.ToString(value.Value(r)); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
	// 1,204 steps of next.
	calls, inPlace := 0, 0
	for k, n := range v.HandoffCensus() {
		switch {
		case strings.HasPrefix(k, "CALL "):
			calls += n
		case strings.HasPrefix(k, "GOCALL "):
			inPlace += n
		}
	}
	if calls > 60 || inPlace < 1100 {
		t.Fatalf("%d calls handed off, %d made in place, want at most 60 and at least 1,100: %v", calls, inPlace, v.HandoffCensus())
	}
}
