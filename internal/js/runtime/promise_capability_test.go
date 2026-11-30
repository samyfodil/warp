package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runOutTiers runs src on the bytecode tier and on baseline code with a global out(s) that records
// ToString(s), the microtasks drained, and returns each tier's record joined by "|".
func runOutTiers(t *testing.T, src string) (bc, nat string) {
	t.Helper()
	p := compileProgram(t, src)
	run := func(opts ...Option) string {
		v := New(mem.New(1<<25, 1<<19), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		var rec []string
		fn, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			s, err := vm.toStringErr(arg(args, 0))
			rec = append(rec, s)
			return value.Undefined, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("out", fn); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Run(); err != nil {
			t.Fatalf("run: %v", err)
		}
		return strings.Join(rec, "|")
	}
	return run(), run(WithNative())
}

// Promise.resolve and Promise.reject on %Promise% settle their promise directly, with no capability
// functions, and the resolving functions the constructor and the combinators make share a guard
// array: what each settles, when its reactions run, a thenable's adoption, a throwing then getter, a
// promise returned as is, the guard's first-call-wins and the functions' own properties match node.
func TestPromiseCapabilityPaths(t *testing.T) {
	const src = `
var p1 = Promise.resolve(1);
out(Promise.resolve(p1) === p1);
class Sub extends Promise {}
out(Sub.resolve(p1) === p1);
out(Sub.resolve(1) instanceof Sub);
var thenable = { then(res, rej) { out("then called"); res("adopted"); } };
Promise.resolve(thenable).then(v => out("thenable " + v));
var bad = {}; Object.defineProperty(bad, "then", { get() { throw new Error("getter"); } });
Promise.resolve(bad).catch(e => out("bad " + e.message));
Promise.resolve(p1).then(v => out("p1 " + v));
Promise.reject(new Error("r1")).catch(e => out("reject " + e.message));
var rp = Promise.reject(5);
rp.then(null, r => out("reason " + r));
var sr = Sub.reject(2); out(sr instanceof Sub); sr.catch(() => {});
Sub.reject(2).catch(r => out("sub reject " + r));
var res, rej;
var p2 = new Promise((a, b) => { res = a; rej = b; });
out(res.length + "," + JSON.stringify(res.name) + "," + Object.getOwnPropertyNames(res).join("+"));
try { new res(); } catch (e) { out(e instanceof TypeError); }
res("first"); res("second"); rej("third");
p2.then(v => out("p2 " + v), r => out("p2 rejected " + r));
var p3 = new Promise((a, b) => { b("no"); a("yes"); });
p3.then(v => out("p3 " + v), r => out("p3 rejected " + r));
var p4 = new Promise(a => { Promise.resolve().then(() => a(p4)); });
p4.catch(e => out("p4 " + (e instanceof TypeError)));
var p5 = new Promise(() => { throw new Error("executor"); });
p5.catch(e => out("p5 " + e.message));
var p6 = new Promise(a => { a(7); throw new Error("after"); });
p6.then(v => out("p6 " + v));
var calls = [];
var fake = { then(f, r) { calls.push(f, r); } };
var all = Promise.all([fake, 3]);
all.then(v => out("all " + v.join(",")));
Promise.resolve().then(() => {
	out("fake fns " + calls.length + " " + calls[0].length + " " + JSON.stringify(calls[0].name));
	calls[0]("x"); calls[0]("y"); calls[1]("z");
});
Promise.allSettled([Promise.reject(1), 2]).then(v => out("settled " + v.map(e => e.status + ":" + (e.value ?? e.reason)).join(",")));
Promise.any([Promise.reject(1), Promise.resolve(9)]).then(v => out("any " + v));
Promise.race([new Promise(() => {}), Promise.resolve("race")]).then(v => out(v));
var n = 0;
for (var i = 0; i < 300; i++) { Promise.resolve(i).then(v => { n += v; }); new Promise(a => a(i)).then(v => { n += v; }); }
Promise.resolve().then(() => {}).then(() => {}).then(() => out("hot " + n));
`
	const want = "true|false|true|true|1,\"\",length+name|true|then called|bad getter|p1 1|reject r1|reason 5|sub reject 2|p2 first|p3 rejected no|p5 executor|p6 7|fake fns 2 1 \"\"|thenable adopted|p4 true|settled rejected:1,fulfilled:2|any 9|race|all x,3|hot 89700"
	bc, nat := runOutTiers(t, src)
	if bc != want || nat != want {
		t.Fatalf("bytecode %q\nnative   %q\nwant     %q", bc, nat, want)
	}
}
