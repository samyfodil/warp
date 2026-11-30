package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// TestPromiseAllNativeElements: Promise.all takes plain promises and primitives with no element
// function (aggThenNative) and the rest (an own then, a thenable, a subclass instance) through
// Invoke(then); results, rejections and job order are node's, on both tiers and under GC stress.
func TestPromiseAllNativeElements(t *testing.T) {
	const src = `var log = [];
var r1 = Promise.resolve("a");
var pend; var p2 = new Promise(r => { pend = r; });
var own = Promise.resolve("own"); own.then = function (f, g) { log.push("own-then"); return Promise.prototype.then.call(this, f, g); };
var thenable = { then(f) { log.push("thenable-then"); f("th"); } };
class Sub extends Promise {}
var sub = Sub.resolve("sub");
Promise.all([r1, 1, p2, own, thenable, sub, "s"]).then(v => log.push("all1 " + v.join(",")));
Promise.all([Promise.reject(new Error("e1")), r1]).then(() => log.push("bad"), e => log.push("all2 rejected " + e.message));
Promise.all([]).then(v => log.push("all3 empty " + v.length));
Promise.all([r1, 2]).then(v => log.push("all4 " + v.join(",")));
var late = Promise.reject(new Error("late")); late.catch(() => {});
Promise.all([p2, late]).catch(e => log.push("all5 " + e.message));
Promise.resolve().then(() => log.push("t1")).then(() => log.push("t2")).then(() => { log.push("t3"); pend("p2"); }).then(() => log.push("t4")).then(() => log.push("t5")).then(() => log.push("t6"));
`
	const want = "own-then|thenable-then|all3 empty 0|t1|all2 rejected e1|all4 a,2|all5 late|t2|t3|t4|all1 a,1,p2,own,th,sub,s|t5|t6"
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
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
			m := mem.New(8<<20, 1<<17)
			m.SetGCStress(stress)
			v := New(m, opts...)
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
				t.Errorf("native=%v stress=%v:\n got %s\nwant %s", native, stress, s, want)
			}
		}
	}
}
