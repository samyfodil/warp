package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A host frame at a site shows its position and, as V8 names a method call, its receiver's type;
// MoveHostFrame moves it to another call of its function; its receiver is a GC root, so an object only
// the frame holds keeps its type through collections; and it is strict library code, hiding its
// receiver from the stack trace API.
//
// Ablate: drop the hostFrames loop from markRoots (under GC stress the freed receiver's type lookup
// panics); leave m.hostLine unread in frameInfo (the positions go); drop frameHostCall from the pushed
// frame (the type goes).
func TestHostFrameSite(t *testing.T) {
	for _, stress := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		recv, err := v.EvalScript(`(() => { class Emitter {} return new Emitter(); })()`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.EvalScript(`
			var trace = () => new Error().stack.split('\n').filter((l) => l.includes('node:')).map((l) => l.trim()).join(' | ');
			var site = () => { Error.prepareStackTrace = (e, cs) => cs; const cs = new Error().stack; delete Error.prepareStackTrace;
				return cs.filter((c) => c.getFunctionName() === 'emit').map((c) => c.getTypeName() + ':' + typeof c.getThis()).join(' | '); };`); err != nil {
			t.Fatal(err)
		}
		v.mem.SetGCStress(stress)
		v.PushHostFrame(v.HostSite("emit", "node:events", 507, 28), recv, value.Undefined) // only the frame holds recv now
		var got []string
		for _, src := range []string{`[1, 2, 3].map((x) => ({ x })); trace()`, `site()`, ``} {
			if src == "" {
				v.MoveHostFrame(v.HostSite("emit", "node:events", 519, 35))
				src = `trace()`
			}
			s, err := v.EvalScript(src)
			if err != nil {
				t.Fatal(err)
			}
			str, err := v.toStringErr(s)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, str)
		}
		v.PopHostFrame()
		s, err := v.EvalScript(`trace()`)
		if err != nil {
			t.Fatal(err)
		}
		str, err := v.toStringErr(s)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, str)
		want := []string{"at Emitter.emit (node:events:507:28)", "Emitter:undefined", "at Emitter.emit (node:events:519:35)", ""}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("gc stress %v, step %d: got %q, want %q", stress, i, got[i], want[i])
			}
		}
		v.Close()
	}
}
