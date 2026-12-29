//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/hot"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// tier2InstallPrograms exercise what the second tier's installation must keep: calls into the body,
// recursion with baseline activations live across the swap, loops moving onto the body at a back
// edge, handoffs, throws caught across frames and stack traces naming body offsets.
var tier2InstallPrograms = []struct{ name, src string }{
	{"calls", `function add(a, b) { return a + b; }
		let s = 0; for (let i = 0; i < 50; i++) s = add(s, i); String(s)`},
	{"recursion", `function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); } String(fib(15))`},
	{"loop", `function sum(n) { let s = 0; for (let i = 0; i < n; i++) s += i * 2; return s; }
		String(sum(3) + sum(100000))`},
	{"nested loops", `function grid(n) { let c = 0; for (let i = 0; i < n; i++) for (let j = 0; j < n; j++) if ((i ^ j) & 1) c++; return c; }
		String(grid(300))`},
	{"objects", `function mk(i) { return {a: i, b: [i, i + 1], s: "x" + i}; }
		let t = 0; for (let i = 0; i < 200; i++) { const o = mk(i); t += o.a + o.b[1] + o.s.length; } String(t)`},
	{"throw", `function f(i) { if (i % 7 === 3) throw new Error("e" + i); return i; }
		function g(n) { let c = 0; for (let i = 0; i < n; i++) { try { c += f(i); } catch (e) { c -= e.message.length; } } return c; }
		String(g(100))`},
	{"stack", `function inner() { return new Error("x").stack.split("\n").length; }
		function outer() { return inner(); } let k = 0; for (let i = 0; i < 20; i++) k += outer(); String(k > 0)`},
	{"closures", `function counter() { let c = 0; return () => ++c; } const cs = [];
		for (let i = 0; i < 30; i++) cs.push(counter()); let t = 0; for (const c of cs) { c(); t += c(); } String(t)`},
	{"nested", `function f(n) { return n > 0 ? [n].map(x => f(x - 1))[0] + 1 : 0; }
		function h(n) { return n > 0 ? [n].map(x => h(x - 1))[0] + g(n) : 0; } function g(x) { return x * 2; }
		let t = 0; for (let i = 0; i < 20; i++) t += f(8) + h(6); String(t)`},
	{"nested in Go", `function a(n) { let r = 0; if (n > 0) "x".replace("x", () => { r = a(n - 1); return "y"; }); return b(n) + r; }
		function b(n) { return n + 1; } let t = 0; for (let i = 0; i < 10; i++) t += a(6); String(t)`},
	{"generators", `function* gen(n) { for (let i = 0; i < n; i++) yield i; } let t = 0; for (const v of gen(50)) t += v; String(t)`},
	{"classes", `class P { constructor(x) { this.x = x; } get d() { return this.x * 2; } }
		class Q extends P { constructor(x) { super(x + 1); } } let t = 0; for (let i = 0; i < 40; i++) t += new Q(i).d; String(t)`},
}

// TestTier2RelinkForced runs every program with the trivial second tier forced at each function's
// first, second and fifth call (activations of its older code still live), and with a recording body
// from the second call to the sixth: the results match the bytecode tier's, functions install, calls
// enter the body and loops move onto it.
func TestTier2RelinkForced(t *testing.T) {
	for _, th := range [][2]uint32{{1, 1}, {2, 2}, {5, 5}, {2, 6}} {
		calls := th[0]
		restore := SetTier2ForTest("relink", calls)
		tier2Forced.hot = th[1]
		var total Tier2Stats
		for _, p := range tier2InstallPrograms {
			want := evalStrTier(t, p.src)
			v := evalTier2VM(t, p.src)
			if got := v.got; got != want {
				t.Errorf("calls %v %s: tier 2 %q, bytecode %q", th, p.name, got, want)
			}
			s, ok := v.vm.Tier2Stats()
			if !ok {
				t.Fatalf("%s: no second tier", p.name)
			}
			total.Installed += s.Installed
			total.Recording += s.Recording
			total.Entries += s.Entries
			total.OSR += s.OSR
		}
		restore()
		t.Logf("calls %v: %+v", th, total)
		if total.Installed == 0 || total.Entries == 0 || total.OSR == 0 || th[1] > th[0] && total.Recording == 0 {
			t.Errorf("calls %v: %+v, want installs, entries and OSR, and recording bodies past warm", th, total)
		}
	}
}

// TestTier2Background: WithTier2 compiles a hot function on the background goroutine and the JS thread
// installs it at a later tick, without waiting; the calls after it and the running loop move onto it.
// On a loaded machine the program can end before the background goroutine has compiled anything, so
// the test calls run again until code is installed and run: later ticks to install at, the JS thread
// never waiting for a compile.
func TestTier2Background(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	defer SetTier2ThresholdsForTest(10, 100)()
	defs := `function step(x, i) { return (x * 31 + i) % 1000003; }
		function run(n) { let x = 1; for (let i = 0; i < n; i++) x = step(x, i); return x; }`
	src := defs + `
		let r = 0; for (let k = 0; k < 40; k++) r = (r + run(20000)) % 1000003; String(r)`
	want := evalStrTier(t, src)
	wantRun := evalStrTier(t, defs+`
		String(run(20000))`)
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<24, 1<<17), WithNative(), WithTier2("relink"))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.strContentBE(got.Ref()); s != want {
		t.Fatalf("tier 2 %q, bytecode %q", s, want)
	}
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := v.Tier2Stats()
	calls := 0
	for deadline := time.Now().Add(time.Minute); (s.Installed == 0 || s.Entries+s.OSR == 0) && time.Now().Before(deadline); calls++ {
		got, err := v.Call(run, value.Undefined, []value.Value{value.Number(20000)})
		if err != nil {
			t.Fatal(err)
		}
		if n := strconv.FormatFloat(got.Number(), 'f', -1, 64); n != wantRun {
			t.Fatalf("run(20000) %s on tier 2, bytecode %s", n, wantRun)
		}
		s, _ = v.Tier2Stats()
	}
	t.Logf("%+v after %d more calls", s, calls)
	if s.Installed == 0 || s.Entries+s.OSR == 0 {
		t.Fatalf("%+v: want an install and code run on it", s)
	}
}

// tier2Panicky is a second tier whose compiles panic.
type tier2Panicky struct{}

func (tier2Panicky) Compile(*baseline.Tier2Request) (*baseline.Tier2Code, error) { panic("zzpanic") }

func init() { baseline.RegisterTier2("zzpanic", tier2Panicky{}) }

// TestTier2CompilePanic: a background compile that panics declines its function, which runs on, the
// process goes on, and the perf map's side file names the function and the panic.
func TestTier2CompilePanic(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	defer SetTier2ThresholdsForTest(10, 100)()
	src := `function step(x, i) { let y = x; for (let k = 0; k < 2; k++) y = (y * 31 + i) % 1000003; return y; }
		let r = 1; for (let i = 0; i < 300000; i++) r = step(r, i); String(r)`
	want := evalStrTier(t, src)
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<24, 1<<17), WithNative(), WithTier2("zzpanic"), WithPerfMap(hostos.Real()))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.strContentBE(got.Ref()); s != want {
		t.Fatalf("tier 2 %q, bytecode %q", s, want)
	}
	if s, _ := v.Tier2Stats(); s.Panics == 0 || s.Installed != 0 {
		t.Fatalf("%+v: want panics declined, nothing installed", s)
	}
	// The perf map's side file says why.
	skipWithoutTmp(t)
	log, err := os.ReadFile(fmt.Sprintf("/tmp/perf-%d.tier2", os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), " test.js declined: runtime: tier-2 compile panicked: zzpanic") &&
		!strings.Contains(string(log), " test.js:1 declined: runtime: tier-2 compile panicked: zzpanic") {
		t.Fatalf("no decline in:\n%s", log)
	}
}

// TestTier2Revert: a function whose activations keep leaving its tier-2 body, here by throws its
// handler catches in the baseline code, goes back to its baseline code for good, with the right
// result.
func TestTier2Revert(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	defer SetTier2ThresholdsForTest(10, 100)()
	defer func(old int) { tier2MaxReturns = old }(tier2MaxReturns)
	tier2MaxReturns = 4
	src := `function f(n) { let s = 0; for (let i = 0; i < n; i++) { try { if (i % 3 == 0) throw i; s += i; } catch (e) { s -= 1; } } return s; }
		let r = 0; for (let k = 0; k < 40; k++) r += f(20000); String(r)`
	want := evalStrTier(t, src)
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<24, 1<<17), WithNative(), WithTier2("relink"))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.strContentBE(got.Ref()); s != want {
		t.Fatalf("tier 2 %q, bytecode %q", s, want)
	}
	s, _ := v.Tier2Stats()
	t.Logf("%+v", s)
	if s.Reverted == 0 {
		t.Fatalf("%+v: want f reverted", s)
	}
}

// TestTier2SiteEntry: a function with tier-2 code keeps its baseline code's call and site entries in
// its native table entry, so calls from code enter it directly rather than through the call kernel's
// miss path.
func TestTier2SiteEntry(t *testing.T) {
	src := `function add(a, b) { return a + b; }
		function run(n) { let s = 0; for (let i = 0; i < n; i++) s = add(s, i); return s; }
		let r = 0; for (let k = 0; k < 20; k++) r += run(500); String(r)`
	want := evalStrTier(t, src)
	for _, name := range []string{"relink", "b"} {
		restore := SetTier2ForTest(name, 2)
		v := evalTier2VM(t, src)
		restore()
		if v.got != want {
			t.Errorf("%s: tier 2 %q, bytecode %q", name, v.got, want)
		}
		vm, direct := v.vm, 0
		for idx, st := range vm.t2.state {
			if st != t2Done {
				continue
			}
			e := vm.nat.Tab + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.FnTabEntrySize
			site, call := vm.mem.ReadUint64(e+mem.FnTabSiteOff), vm.mem.ReadUint64(e+mem.FnTabCallOff)
			if site == vm.nat.SiteMiss {
				continue
			}
			if code := vm.nat.Fns[idx].Code; site != code.SiteEntryAddr() || call != code.CallEntryAddr() || call == 0 {
				t.Errorf("%s: function %d's entry: site %#x call %#x, code's %#x %#x", name, idx, site, call,
					code.SiteEntryAddr(), code.CallEntryAddr())
			}
			direct++
		}
		if s, _ := vm.Tier2Stats(); s.Installed == 0 || direct == 0 {
			t.Errorf("%s: %+v, %d functions with tier-2 code entered directly, want some", name, s, direct)
		}
	}
}

// A function whose int32 guards keep deoptimizing once its operands turn to doubles is compiled again
// with those instructions generic, and its results stay the bytecode tier's. (The function is an array element
// so that the bytecode compiler does not splice it into its callers.)
//
// Ablate: make tier2Deopts return at once; Reoptimized stays 0.
func TestTier2Reoptimize(t *testing.T) {
	src := `const run = [function(n, x) { let s = 0; for (let i = 0; i < n; i++) s = (s + i * x) % 1000003; return s; }][0];
		let r = 0; for (let k = 0; k < 20; k++) r += run(50, 3);
		for (let k = 0; k < 200; k++) r += run(50, k % 2 ? 1.5 : 2.25);
		for (let k = 0; k < 20; k++) r += run(50, 7); String(r)`
	want := evalStrTier(t, src)
	restore, restoreHot := SetTier2ForTest("b", 2), SetTier2HotForTest(10)
	v := evalTier2VM(t, src)
	restoreHot()
	restore()
	if v.got != want {
		t.Errorf("tier 2 %q, bytecode %q", v.got, want)
	}
	if s, _ := v.vm.Tier2Stats(); s.Reoptimized == 0 || s.Installed < 2 {
		t.Errorf("%+v, want a function compiled again", s)
	}
}

// Field accesses speculated at the entry a name had while warming up deopt at the first of them once
// receivers hold it elsewhere; the recompile makes every access of that name generic, not one site
// per compile.
//
// Ablate: have tier2Reoptimize mark the failing instruction alone; it compiles again once per site.
// Have genericOp leave SETPROP out; the write keeps its field store, and the function reverts.
func TestTier2ReoptimizeByName(t *testing.T) {
	src := `const run = [function(o, n) { let s = 0; for (let i = 0; i < n; i++) { s += o.count; o.count = o.count + 1; if (o.count > 1000) o.count = 0; s += o.count & 7; } return s; }][0];
		let r = 0; const p = { count: 1, a: 2 }, q = { a: 2, count: 1 }; for (let k = 0; k < 300; k++) r += run(k < 150 ? p : q, 20); String(r)`
	want := evalStrTier(t, src)
	restore, restoreHot := SetTier2ForTest("b", 2), SetTier2HotForTest(10)
	v := evalTier2VM(t, src)
	restoreHot()
	restore()
	if v.got != want {
		t.Errorf("tier 2 %q, bytecode %q", v.got, want)
	}
	if s, _ := v.vm.Tier2Stats(); s.Reoptimized != 1 || s.Reverted != 0 {
		t.Errorf("%+v, want one recompile", s)
	}
}

// A function called once, whose one activation ticks warm on its baseline code, gets its recording
// body installed at another function's yield (g's loop ticks it far more often); it moves onto the
// body at its next tick (OSR), which records the window after, so its compile waits for that window:
// its property read is a field load.
//
// Ablate: make tier2MaxWaits 0; f compiles with nothing recorded and emits no field load.
func TestTier2WaitsForRecording(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	defer SetTier2ThresholdsForTest(20, 400)()
	defer compiler.SetInlineForTest(false)()
	src := `const g = [function(i) { let r = 0; for (let k = 0; k < 16; k++) r += k & i; return r; }][0];
		function f(o, n) { let s = 0; for (let i = 0; i < n; i++) s += o.x + g(i); return s; }
		String(f({ x: 1 }, 2000000))`
	want := evalStrTier(t, src)
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	before := hot.FieldLoadsForTest()
	v := New(mem.New(1<<24, 1<<17), WithNative(), WithTier2("b"))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.strContentBE(got.Ref()); s != want {
		t.Fatalf("tier 2 %q, bytecode %q", s, want)
	}
	if hot.FieldLoadsForTest() == before {
		s, _ := v.Tier2Stats()
		t.Fatalf("f emitted no field load: %+v", s)
	}
}

// tier2Capture is a second tier that keeps the requests it gets and compiles as relink does.
type tier2Capture struct {
	mu   sync.Mutex
	reqs []*baseline.Tier2Request
}

func (c *tier2Capture) Compile(req *baseline.Tier2Request) (*baseline.Tier2Code, error) {
	c.mu.Lock()
	c.reqs = append(c.reqs, req)
	c.mu.Unlock()
	var k baseline.Linker
	return k.LinkBody(req)
}

var tier2Captured = &tier2Capture{}

func init() { baseline.RegisterTier2("zzcapture", tier2Captured) }

// tier2RequestFor is the last tier-2 request the capture got for art's function name, or nil. A
// recording body compiles on the background goroutine, which a short program can outlast (one P: it
// runs only once the program ends), so while none has come, more runs on v.
func tier2RequestFor(t *testing.T, v *VM, art *bytecode.Artifact, name, more string) *baseline.Tier2Request {
	t.Helper()
	for range 300 {
		var req *baseline.Tier2Request
		tier2Captured.mu.Lock()
		for _, r := range tier2Captured.reqs {
			if r.Art == art && r.Art.Funcs[r.Fi].Name == name {
				req = r
			}
		}
		tier2Captured.mu.Unlock()
		if req != nil {
			return req
		}
		time.Sleep(10 * time.Millisecond)
		if _, err := v.EvalScript(more); err != nil {
			t.Fatal(err)
		}
	}
	return nil
}

// TestTier2Feedback: a warm function runs a recording body whose sites keep what they saw, and its
// tier-2 compile gets it: a property site's own inline-cache entry, a call site's one callee, an
// arithmetic site's operand kinds (an int32, a double or NaN).
func TestTier2Feedback(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	defer SetTier2ThresholdsForTest(20, 400)()
	defer compiler.SetInlineForTest(false)() // the loop's call would run f's body in place: f stays a function of its own
	src := `function g(v) { return v + 1; }
		function f(o) { o.z = o.x; return g(o.y) + o.z + (o.a - o.w); }
		let t = 0; for (let i = 0; i < 300000; i++) { const o = {a: 1, x: i, y: 2, w: i & 1 ? NaN : 0.5}; t += f(o) || 0; } String(t)`
	want := evalStrTier(t, src)
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<24, 1<<17), WithNative(), WithTier2("zzcapture"))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.strContentBE(got.Ref()); s != want {
		t.Fatalf("tier 2 %q, bytecode %q", s, want)
	}
	req := tier2RequestFor(t, v, art, "f", "for (let i = 0; i < 300000; i++) f({a: 1, x: i, y: 2, w: i & 1 ? NaN : 0.5});")
	s, _ := v.Tier2Stats()
	t.Logf("%+v", s)
	if req == nil || req.Feedback == nil {
		t.Fatalf("no tier-2 request with feedback for f: %+v", s)
	}
	// f's CALL returns into its baseline template, which the base names for a deopt.
	fn, call := &art.Funcs[req.Fi], int32(-1)
	for pc := range int32(fn.Length) / bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(art.Code, int(fn.Entry)+int(pc)*bytecode.InstrSize); op == bytecode.OpCall && call < 0 {
			call = pc
		}
	}
	if r := req.Base.CallResumes; call < 0 || len(r) != 1 || r[0].PC != call || r[0].Off <= req.Base.Offsets[call] || r[0].Off >= req.Base.Offsets[call+1] {
		t.Fatalf("call resumes %v, CALL at pc %d", r, call)
	}
	if s, next := req.Feedback.Site(call), req.Feedback.Site(call+1); s == nil || s.Op != bytecode.OpCall || next != nil && next.PC != call+1 {
		t.Fatalf("Site(%d) %+v, Site(%d) %+v: want the CALL, then no site or its own", call, s, call+1, next)
	}
	var props, plain, calls, adds, subs int
	for _, site := range req.Feedback.Sites {
		t.Logf("pc %d %v ic %v callee %d kinds %#x", site.PC, site.Op, site.IC[:3], site.Callee, site.Kinds)
		switch site.Op {
		case bytecode.OpAdd:
			// g's result and o.z: Numbers, int32s.
			if site.Kinds == [2]uint32{1 << value.KindNumber, 1 << value.KindNumber} {
				adds++
			}
		case bytecode.OpSub:
			// o.a, an int32, less o.w, 0.5 or NaN.
			if site.Kinds == [2]uint32{1 << value.KindNumber, 1<<value.KindNumber | baseline.KindNotInt32} {
				subs++
			}
		case bytecode.OpGetProp, bytecode.OpSetProp:
			if site.IC != [len(site.IC)]uint32{} {
				props++
			}
			// Every read's receiver is the plain object o.
			if site.Op == bytecode.OpGetProp && site.Recv == baseline.RecvPlain {
				plain++
			}
		case bytecode.OpCall:
			if site.Callee != 0 && site.Callee != baseline.CalleeMegamorphic && art.Funcs[int(site.Callee)-1-int(req.Self)+req.Fi].Name == "g" {
				calls++
			}
		}
	}
	if props == 0 || plain != 5 || calls != 1 || adds == 0 || subs != 1 {
		t.Fatalf("filled property sites %d, reads of plain receivers %d, monomorphic calls of g %d, int32 adds %d, mixed subtractions %d",
			props, plain, calls, adds, subs)
	}
}

// A loop's test records its operands' kinds in a recording body that an activation enters at the
// loop's back edge (OSR): the recording link does not rotate the loop, whose back edge would run the
// test unrecorded (baseline.LoopTest).
//
// Ablate: let the recording link rotate loops; the JUMPIFNOTLT site records nothing.
func TestTier2FeedbackLoopTest(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	defer SetTier2ThresholdsForTest(20, 400)()
	defer compiler.SetInlineForTest(false)()
	src := `function f(n, x) { let s = 0; for (let i = 0; i < n; i++) s = (s + i * x) % 1000003; return s; }
		let t = 0; for (let k = 0; k < 3; k++) t += f(100000, 3); String(t)`
	want := evalStrTier(t, src)
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<24, 1<<17), WithNative(), WithTier2("zzcapture"))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.strContentBE(got.Ref()); s != want {
		t.Fatalf("tier 2 %q, bytecode %q", s, want)
	}
	req := tier2RequestFor(t, v, art, "f", "for (let k = 0; k < 3; k++) f(100000, 3);")
	if req == nil || req.Feedback == nil {
		s, _ := v.Tier2Stats()
		t.Fatalf("no tier-2 request with feedback for f: %+v", s)
	}
	tests := 0
	for _, site := range req.Feedback.Sites {
		if site.Op == bytecode.OpJumpIfNotLt {
			if site.Kinds != [2]uint32{1 << value.KindNumber, 1 << value.KindNumber} {
				t.Fatalf("loop test at pc %d recorded %#x, want int32s", site.PC, site.Kinds)
			}
			tests++
		}
	}
	if tests != 1 {
		t.Fatalf("%d loop tests among the sites, want 1", tests)
	}
}

type tier2Run struct {
	got string
	vm  *VM
}

// evalTier2VM is evalStrTier on baseline code, keeping the VM.
func evalTier2VM(t *testing.T, src string) tier2Run {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	v := New(mem.New(1<<24, 1<<17), WithNative())
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	got, err := v.Run()
	switch {
	case err != nil:
		return tier2Run{"<threw> " + err.Error(), v}
	case got.IsString():
		return tier2Run{v.strContentBE(got.Ref()), v}
	}
	return tier2Run{got.String(), v}
}

// TestTier2CallResumes: a call instruction's resume in Linked.CallResumes is the offset the call
// kernel writes into its callee's call record, which a deoptimization materializing that callee's
// frame has to write.
func TestTier2CallResumes(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	defer SetTier2ThresholdsForTest(1<<20, 1<<21)()
	src := `function g(n) { let s = 0; for (let i = 0; i < n; i++) s += i; return s + probe(); }
		function f() { const a = g(3); return a + 1; }
		f()`
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<24, 1<<17), WithNative(), WithTier2("relink"))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	var caller, off int
	probe, err := v.DefineHostFunc(func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
		cur := vm.mem.ReadUint64(mem.HdrCurrent)
		frame, fn := mem.Ref(uint32(cur)), int(uint32(cur>>32))
		_, caller, off, _ = vm.readNativeCallRecord(frame, vm.nat.Fns[fn].NumRegs)
		return value.Number(0), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("probe", probe); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	fi := -1
	for i, fn := range art.Funcs {
		if fn.Name == "f" {
			fi = i
		}
	}
	if caller != fi {
		t.Fatalf("g's caller is flat function %d, want f, %d", caller, fi)
	}
	var k baseline.Linker
	k.SetCounting(true)
	k.SetIndirect(v.base.linker.Indirect())
	k.SetSites(v.nat.Fns[fi].Sites)
	k.SetCallSites(v.nat.Fns[fi].CallSites)
	l, err := k.Link(art, fi, fi)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.CallResumes) != 1 || int(l.CallResumes[0].Off) != off {
		t.Fatalf("f's call resumes %v, g's call record names %d", l.CallResumes, off)
	}
}
