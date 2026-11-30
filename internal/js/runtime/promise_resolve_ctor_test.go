package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// TestPromiseResolveConstructor: await and Promise.resolve take a promise unchanged when its
// constructor is %Promise%, read from data while the promise protector holds and through the Get
// (which an own constructor getter observes) otherwise; a subclass instance or a changed
// Promise.prototype.constructor makes a new promise. The logs are node's, on both tiers.
func TestPromiseResolveConstructor(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`var log = [];
var p = Promise.resolve(1);
log.push(Promise.resolve(p) === p);
var q = Promise.resolve(2);
Object.defineProperty(q, "constructor", { get() { log.push("ctor-get"); return Promise; } });
log.push(Promise.resolve(q) === q);
class P extends Promise {}
var r = P.resolve(3);
log.push(Promise.resolve(r) === r, P.resolve(r) === r);
(async () => { await q; log.push("awaited-q"); await p; log.push("awaited-p"); })();
`, "true|ctor-get|true|false|true|ctor-get|awaited-q|awaited-p"},
		{`var log = [];
var p = Promise.resolve(1);
log.push(Promise.resolve(p) === p);
var Other = function () {};
Promise.prototype.constructor = Other;
log.push(Promise.resolve(p) === p);
(async () => { await p; log.push("awaited"); })();
Promise.resolve().then(() => log.push("t1")).then(() => log.push("t2")).then(() => log.push("t3"));
`, "true|false|t1|t2|awaited|t3"},
	} {
		for _, native := range []bool{false, true} {
			prog, err := parser.Parse("test.js", tc.src)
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
			if s := v.ToString(got); s != tc.want {
				t.Errorf("native=%v:\n got %s\nwant %s", native, s, tc.want)
			}
		}
	}
}
