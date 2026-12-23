package js

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
)

// V8's gc extension: its function's shape, in each realm made while it is on and under the name
// given, what it reads of its options and in which order, and collections that free what nothing
// holds, sync and async, minor and major, in every heap mode; a major-snapshot one writes a heap
// snapshot to its file.
func TestExposeGC(t *testing.T) {
	for _, mode := range []struct {
		name string
		opts []Option
	}{
		{"full", nil},
		{"generational", []Option{WithGenerational(true)}},
		{"incremental", []Option{WithGenerational(true), WithIncrementalMarking(true)}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			dir := t.TempDir()
			r := newRT(t, append([]Option{WithExposeGC("gc"), WithHost(hostos.Real())}, mode.opts...)...)
			run := func(src string) string {
				t.Helper()
				return must(t)(r.RunString(src)).String()
			}
			for _, c := range []struct{ src, want string }{
				{`JSON.stringify(Object.getOwnPropertyDescriptor(globalThis, "gc"))`, `{"writable":true,"enumerable":true,"configurable":false}`},
				{`[Reflect.ownKeys(gc), gc.length, gc.name, String(gc)].join()`, "length,name,arguments,caller,prototype,0,gc,function gc() { [native code] }"},
				{`JSON.stringify([Object.getOwnPropertyDescriptor(gc, "prototype"), Object.getOwnPropertyDescriptor(gc, "caller")])`,
					`[{"value":{},"writable":true,"enumerable":false,"configurable":false},{"value":null,"writable":false,"enumerable":false,"configurable":false}]`},
				{`const o = new gc(); [typeof o, Object.getPrototypeOf(o) === gc.prototype].join()`, "object,true"},
				{`JSON.stringify([gc(), gc(1), gc({}), gc(null), gc({type: "minor"}), gc({type: "major", flavor: "last-resort"}), gc(() => 1)])`,
					"[null,null,null,null,null,null,null]"},
				{`var reads = []; const spy = (v) => new Proxy({}, {get(t, k) { reads.push(k); return v[k]; }});
					gc(spy({})); gc(spy({type: "minor", filename: "x"})); reads.join()`, "type,execution,flavor,type,execution,flavor"},
				{`try { gc({type: "major", get flavor() { throw new TypeError("flavor"); }}); } catch (e) { String(e) }`, "TypeError: flavor"},
				{`gc({type: {toString() { throw 1; }}})`, "undefined"},
			} {
				if got := run(c.src); got != c.want {
					t.Errorf("%s: %s, want %s", c.src, got, c.want)
				}
			}

			// What nothing holds is freed: WeakRef targets are kept until their job ends, so each
			// script sees the collection of the one before's.
			for _, c := range []struct{ make, collect, want string }{
				{`var w = new WeakRef({});`, `gc(); String(w.deref())`, "undefined"},
				{`var w = new WeakRef({});`, `gc({type: "major", flavor: "last-resort"}); String(w.deref())`, "undefined"},
				{`var w = new WeakRef({}), fin = [], reg = new FinalizationRegistry((h) => fin.push(h)); reg.register({}, "held");`,
					`gc(); String(w.deref())`, "undefined"},
				{`var w = new WeakRef({}), after; gc({execution: "async"}).then((v) => after = [v, w.deref()].join());`, `after`, ","},
			} {
				run(c.make)
				if got := run(c.collect); got != c.want {
					t.Errorf("%s then %s: %s, want %s", c.make, c.collect, got, c.want)
				}
			}
			if got := run(`fin.join()`); got != "held" {
				t.Errorf("finalized %q", got)
			}
			if got := run(`var order = []; const p = gc({execution: "async"}); p.then((v) => order.push("gc " + v));
				Promise.resolve().then(() => order.push("micro")); p instanceof Promise`); got != "true" {
				t.Errorf("async: %s", got)
			}
			if got := run(`order.join()`); got != "micro,gc undefined" {
				t.Errorf("async order: %s", got)
			}

			snap := filepath.Join(dir, "x.heapsnapshot")
			run(`gc({type: "major-snapshot", filename: ` + strconv.Quote(snap) + `})`)
			b, err := os.ReadFile(snap)
			if err != nil || !strings.HasPrefix(string(b), `{"snapshot":{"meta":`) {
				t.Errorf("snapshot: %v %.40q", err, b)
			}

			ctx := must(t)(r.NewContext(nil))
			r.SetExposeGC("")
			off := must(t)(r.NewContext(nil))
			for _, c := range []struct {
				ctx  Value
				want string
			}{{ctx, "function"}, {off, "undefined"}} {
				if got := must(t)(r.RunScriptInContext(c.ctx, "c.js", "typeof gc", Value{})).String(); got != c.want {
					t.Errorf("context: %s, want %s", got, c.want)
				}
			}
		})
	}
	r := newRT(t, WithExposeGC("collect"))
	if got := must(t)(r.RunString(`[typeof gc, typeof collect, collect.name].join()`)).String(); got != "undefined,function,collect" {
		t.Errorf("named: %s", got)
	}
	// Deferred, the first realm's extension comes after the globals made before InstallExtensions; a
	// context gets its own at once.
	r = newRT(t, WithExposeGC("gc"), WithDeferredExtensions())
	if got := must(t)(r.RunString(`var before = 1; typeof gc`)).String(); got != "undefined" {
		t.Errorf("deferred: %s", got)
	}
	ctx := must(t)(r.NewContext(nil))
	if got := must(t)(r.RunScriptInContext(ctx, "c.js", "typeof gc", Value{})).String(); got != "function" {
		t.Errorf("deferred context: %s", got)
	}
	if err := r.InstallExtensions(); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`Object.keys(globalThis).join()`)).String(); got != "before,gc" {
		t.Errorf("deferred keys: %s", got)
	}
	if got := must(t)(newRT(t).RunString(`typeof gc`)).String(); got != "undefined" {
		t.Errorf("default: %s", got)
	}
}
