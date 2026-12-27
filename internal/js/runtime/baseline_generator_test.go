//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Generator, async function and async generator bodies run baseline code across their suspensions
// (docs/68): each resume enters the body's code at the parked instruction, a yield or an await is the
// step that ends the activation, return() runs a finally and throw() reaches a catch inside the body,
// and yield* delegates. The answers are the bytecode tier's, with and without a collection at every
// allocation.
//
// Ablate: make genRunBaseline report false; the bodies resume on the bytecode tier and the count of
// baseline resumes is 0.
func TestBaselineSuspendableBodies(t *testing.T) {
	const src = `
var results = [];
function* g(n) { let s = 0; for (let i = 0; i < n; i++) { s += i; yield s; } return -s; }
function run(n) { const it = g(n); let t = 0, r; while (!(r = it.next()).done) t += r.value; return t * 1000 + r.value; }
function* h(log) { try { yield 1; yield 2; } finally { log.push("f"); } }
function* k() { let c = 0; while (true) { try { yield c; } catch (e) { c += e; } } }
function cases() {
  const log = [], a = h(log); a.next();
  const r1 = a.return(7);
  const b = k(); b.next(); b.throw(5);
  return r1.value * 1000 + b.throw(10).value * 10 + log.length;
}
function* inner() { yield 1; yield 2; return 3; }
function* outer() { const r = yield* inner(); yield r; }
function delegated() { let t = 0; for (const v of outer()) t = t * 10 + v; return t; }
async function a1(x) { let s = 0; for (let i = 0; i < x; i++) s += await i; return s; }
async function* ag() { for (let i = 1; i <= 3; i++) yield i * 2; }
async function useAg() { let t = 0; for await (const v of ag()) t += v; return t; }
function report() { return results.join(","); }
function all() {
  results = [run(20), cases(), delegated()];
  a1(10).then(v => results.push(v));
  useAg().then(v => results.push(v));
}
all`
	run := func(t *testing.T, native, stress bool) (string, uint64) {
		t.Helper()
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		p := compileProgram(t, src)
		v := New(mem.New(1<<24, 1<<18), opts...)
		if native {
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
		} else if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		all, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		v.mem.SetGCStress(stress)
		defer v.mem.SetGCStress(false)
		var res string
		for range 3 {
			if _, err := v.Call(all, value.Undefined, nil); err != nil {
				t.Fatal(err)
			}
			if err := v.RunJobs(); err != nil {
				t.Fatal(err)
			}
			report, err := v.GetProperty(v.GlobalThis(), "report")
			if err != nil {
				t.Fatal(err)
			}
			r, err := v.Call(report, value.Undefined, nil)
			if err != nil {
				t.Fatal(err)
			}
			res = v.ToString(r)
		}
		return res, v.genBaselineRuns
	}
	want, _ := run(t, false, false)
	for _, stress := range []bool{false, true} {
		name := "plain"
		if stress {
			name = "gcstress"
		}
		t.Run(name, func(t *testing.T) {
			defer SetBaselineForTest(true)()
			got, resumes := run(t, true, stress)
			if got != want {
				t.Fatalf("results %q; the bytecode tier answers %q", got, want)
			}
			// Three rounds of the resumes Go makes: the steps of h and k that return() and throw()
			// take, 11 of a1, ag's and useAg's; the next() steps of g, outer and inner machine code
			// makes itself (docs/89).
			if resumes < 25 {
				t.Fatalf("%d resumes on baseline code, want the bodies' (over 25)", resumes)
			}
		})
	}
}
