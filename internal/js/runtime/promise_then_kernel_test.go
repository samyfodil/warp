//go:build arm64 || amd64

package runtime

import (
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runThen loads src, runs it, calls its main with the promise hooks (a hook function the program
// defines) and the rejection tracker as asked, drains the jobs, and renders out, the init hook's calls
// and the tracker's record.
func runThen(t *testing.T, src string, native, track, hooks bool) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct {
		name string
		set  bool
	}{{"getC", false}, {"setC", true}} {
		fn, err := v.NewContinuationFunction(d.set)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal(d.name, fn); err != nil {
			t.Fatal(err)
		}
	}
	v.TrackRejections(track)
	if _, err := v.Run(); err != nil {
		return "THROW: " + err.Error()
	}
	global := func(name string) value.Value {
		r, err := v.getMember(v.GlobalThis().Ref(), name)
		if err != nil {
			t.Fatal(err)
		}
		return value.Value(r)
	}
	if hooks {
		v.SetPromiseHooks(global("hook"), value.Undefined, value.Undefined, value.Undefined)
	}
	if _, err := v.Call(global("main"), value.Undefined, nil); err != nil {
		return "THROW: " + err.Error()
	}
	if err := v.RunJobs(); err != nil {
		return "JOBS: " + err.Error()
	}
	out := v.ToString(global("out"))
	if v.mem.SweepGen() != 0 {
		out += " swept"
	}
	if hooks {
		out += " inits " + v.ToString(global("inits"))
	}
	for _, r := range v.Rejections() {
		reason := v.readCellValue(v.promiseCellOf(r.Promise), value.PromResultOff)
		out += " rej(" + v.ToString(reason) + "," + strconv.FormatBool(r.Handled) + ")"
	}
	return out
}

// TestPromiseThenKernel: Promise.prototype.then's kernel gives what the bytecode tier gives: values,
// the order the reactions run in against awaits and other reactions, the rejection tracker's record,
// the continuation data each reaction runs under, the init hook's calls, and the derived promise's
// class, handing off subclasses, receivers with own properties, a tripped protector and an unhandled
// rejected promise.
func TestPromiseThenKernel(t *testing.T) {
	for _, c := range []struct {
		name, src    string
		track, hooks bool
		handoffs     int
	}{
		{"pending chains", `var out = "", rs = []; function main() {
				for (let i = 0; i < 20; i++) { let res; const p = new Promise(x => res = x);
					p.then(v => { out += "a" + v; return v + 1; }).then(v => { out += "b" + v; }); p.then(v => { out += "c" + v; }); rs[i] = res; }
				for (let i = 0; i < 20; i++) rs[i](i); out += "|sync"; }`, false, false, 20},
		{"settled and awaits", `var out = ""; async function a(i) { out += "x" + i; await null; out += "y" + i; }
				function main() { const ps = []; for (let i = 0; i < 10; i++) ps[i] = Promise.resolve(i);
					for (let i = 0; i < 10; i++) { ps[i].then(v => { out += "t" + v; }); a(i); ps[i].then(v => { out += "u" + v; return Promise.resolve(v); }).then(v => out += "w" + v); } }`, false, false, 30},
		{"rejections", `var out = ""; function main() {
				const caught = Promise.reject("e1"); caught.catch(e => out += "c");
				for (let i = 0; i < 5; i++) caught.then(null, e => { out += "h" + i; });
				const fresh = Promise.reject("e2"); fresh.then(v => out += "never", e => out += "late");
				let rej; const pend = new Promise((_, r) => rej = r); pend.then(v => out += "never2");
				pend.then(null, e => out += "p" + e); rej("e3"); }`, true, false, 8},
		{"arguments", `var out = ""; function main() { const p = Promise.resolve(5), q = Promise.reject(6); q.catch(() => {});
				p.then().then(v => out += "a" + v); p.then(1).then(v => out += "b" + v); q.then(undefined, "x").then(null, e => out += "c" + e);
				p.then(v => out += "d" + v, null, 99); q.then(v => 0).catch(e => out += "e" + e); }`, false, false, 6},
		{"receivers", `var out = ""; class P extends Promise {} function main() {
				const sp = P.resolve(1); const d = sp.then(v => out += "s" + v); out += (d instanceof P) + ",";
				const own = Promise.resolve(2); own.x = 1; own.then(v => out += "o" + v);
				try { Promise.prototype.then.call({}, () => {}); } catch (e) { out += e.constructor.name + ","; }
				const t = Promise.resolve(3), d2 = t.then(v => v); out += (Object.getPrototypeOf(d2) === Promise.prototype) + ",";
				const oc = Promise.resolve(5); oc.constructor = {[Symbol.species]: P}; out += (oc.then(v => v) instanceof P) + ","; }`, false, false, 12},
		{"constructor tripped", `var out = ""; class Q extends Promise {} function main() { Promise.prototype.constructor = Q;
				const d = Promise.resolve(1).then(v => out += "v" + v); out += (d instanceof Q) + ","; }`, false, false, 3},
		{"species tripped", `var out = ""; class Q extends Promise {} function main() {
				Object.defineProperty(Promise, Symbol.species, {get() { return Q; }});
				const d = Promise.resolve(1).then(v => out += "v" + v); out += (d instanceof Q) + ","; }`, false, false, 4},
		{"continuation data", `var out = ""; function main() {
				for (let i = 0; i < 10; i++) { setC({t: i}); Promise.resolve(i).then(v => out += v + "=" + getC().t + ","); } setC(); }`, false, false, 10},
		{"hooks", `var out = "", inits = 0; function hook() { inits++; } function main() {
				for (let i = 0; i < 5; i++) Promise.resolve(i).then(v => out += v);
				Promise.prototype.then.call(Object.setPrototypeOf(Promise.resolve(9), null), v => out += "n" + v); }`, false, true, 13},
		{"collections", `var out = ""; async function main() { let s = 0;
				for (let i = 0; i < 30000; i++) await Promise.resolve(i).then(v => { s += v; return {v, pad: [v, v, v, v]}; });
				out = "s" + s; }`, false, false, 30011},
	} {
		t.Run(c.name, func(t *testing.T) {
			want := runThen(t, c.src, false, c.track, c.hooks)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runThen(t, c.src, true, c.track, c.hooks)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if c.name == "collections" && !strings.HasSuffix(got, " swept") {
				t.Fatalf("no collection ran: %q", got)
			}
			if n > c.handoffs {
				t.Fatalf("%d call handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestPromiseThenLayout: the then kernel finds a list's head word 4 bytes before its tail word, the
// job queue's in the header as a pending promise's in its cell.
func TestPromiseThenLayout(t *testing.T) {
	if mem.HdrJobTail-mem.HdrJobHead != 4 || value.PromReactTailOff-value.PromReactHeadOff != 4 {
		t.Fatal("head word not 4 bytes before the tail word")
	}
}
