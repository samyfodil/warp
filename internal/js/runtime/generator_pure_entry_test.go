package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// TestGeneratorPureEntry: a generator whose entry segment is register loads, local boxes and closures
// runs it at its first resume (pureEntry); its closures, return/throw before the start, arguments and
// this are as node has them, and a default that throws still throws at the call. Both tiers, and
// under GC stress (the frame waits with its registers unset).
func TestGeneratorPureEntry(t *testing.T) {
	const src = `var log = [];
function* a(x) { let s = x; const inc = () => ++s; function twice() { return s * 2; } yield inc(); yield twice(); }
var ga = a(1); log.push(JSON.stringify([ga.next(), ga.next(), ga.next()]));
var gb = a(5); log.push(JSON.stringify(gb.return(9)), JSON.stringify(gb.next()));
var gc = a(5); try { gc.throw(new Error("t")); } catch (e) { log.push("thrown " + e.message); } log.push(JSON.stringify(gc.next()));
function* d(x = (() => { throw new Error("default"); })()) { yield x; }
try { d(); log.push("no throw"); } catch (e) { log.push("call threw " + e.message); }
function* e() { let n = 0; const f = () => n; n = arguments.length; yield f(); }
log.push(e(1, 2, 3).next().value);
var o = { *m(k) { const self = this; yield self === o ? k : -1; } };
log.push(o.m(7).next().value);
function* f(x) { const fs = []; for (let i = 0; i < 3; i++) fs.push(() => i + x); yield fs.map(g => g()).join(","); }
log.push(f(10).next().value);
`
	const want = `[{"value":2,"done":false},{"value":4,"done":false},{"done":true}]|{"value":9,"done":true}|{"done":true}|thrown t|{"done":true}|call threw default|3|7|10,11,12`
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
