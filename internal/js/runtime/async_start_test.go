package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// TestSuspendableStart: an async function's entry segment and its body's first segment run as one
// step, and a generator or async function with an empty entry segment parks without running one. The
// order of side effects, rejections and reactions is node's, on both tiers.
func TestSuspendableStart(t *testing.T) {
	const src = `var log = [];
async function a(x = (log.push("a-default"), 1)) { log.push("a-body " + x); await null; log.push("a-after"); return x; }
async function b(x = (() => { throw new Error("bad default"); })()) { log.push("b-body"); }
async function c(y) { var f = () => y; log.push("c-body " + f()); return f(); }
async function d() { function inner() { return "hoisted"; } log.push("d-body " + inner()); throw new Error("d-throw"); }
async function e() { log.push("e-body " + arguments.length); }
function* g(x = log.push("g-default")) { log.push("g-body"); yield x; }
function* h() { log.push("h-body"); yield 1; }
var o = { async m(k) { log.push("m-body " + (this === o) + " " + k); await 0; return k * 2; } };
log.push("start");
var pa = a(); log.push("after-a");
var pb = b(); log.push("after-b");
var pc = c(7); var pd = d(); e(1, 2, 3);
var pm = o.m(4);
var gi = g(); log.push("after-g"); var hi = h(); log.push("after-h"); gi.next(); hi.next();
pb.catch(err => log.push("b-rejected " + err.message));
pd.catch(err => log.push("d-rejected " + err.message));
pa.then(v => log.push("a-resolved " + v));
pc.then(v => log.push("c-resolved " + v));
pm.then(v => log.push("m-resolved " + v));
Promise.resolve().then(() => log.push("tick1")).then(() => log.push("tick2")).then(() => log.push("tick3"));
`
	const want = "start|a-default|a-body 1|after-a|after-b|c-body 7|d-body hoisted|e-body 3|m-body true 4|g-default|after-g|after-h|g-body|h-body|a-after|b-rejected bad default|d-rejected d-throw|c-resolved 7|tick1|a-resolved 1|m-resolved 8|tick2|tick3"
	for _, native := range []bool{false, true} {
		prog, err := parser.Parse("test.js", src)
		if err != nil {
			t.Fatal(err)
		}
		art, err := compiler.Compile(prog)
		if err != nil {
			t.Fatal(err)
		}
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(8<<20, 1<<17), opts...)
		if err := v.LoadProgram(art); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		got, err := v.EvalScript(`log.join("|")`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != want {
			t.Errorf("native=%v:\n got %s\nwant %s", native, s, want)
		}
	}
}
