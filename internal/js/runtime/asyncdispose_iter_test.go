package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// runWithBuiltins runs src with all built-ins installed, then evaluates expr on the same global; vm.Run drains the microtask queue first, so expr sees state a promise reaction recorded.
func runWithBuiltins(t *testing.T, src, expr string) string {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	v := New(mem.New(8<<20, 1<<17))
	if err := v.LoadByteCode(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	got, err := v.EvalScript(expr)
	if err != nil {
		t.Fatalf("eval(%q): %v", expr, err)
	}
	return v.ToString(got)
}

// TestAsyncIteratorPrototypeAsyncDispose covers %AsyncIteratorPrototype%[@@asyncDispose] (Explicit Resource Management): an own writable+configurable method of length 0 that calls the receiver's `return`, returns a promise for undefined, and routes every abrupt completion to that promise's rejection.
func TestAsyncIteratorPrototypeAsyncDispose(t *testing.T) {
	const proto = `async function* g(){}; ` +
		`var AIP = Object.getPrototypeOf(Object.getPrototypeOf(g.prototype)); ` +
		`var D = AIP[Symbol.asyncDispose]; `

	t.Run("descriptor", func(t *testing.T) {
		got := runWithBuiltins(t, proto+
			`var d = Object.getOwnPropertyDescriptor(AIP, Symbol.asyncDispose);`,
			`[typeof D, D.name, D.length, d.writable, d.enumerable, d.configurable].join("|")`)
		if want := "function|[Symbol.asyncDispose]|0|true|false|true"; got != want {
			t.Errorf("descriptor = %q, want %q", got, want)
		}
	})

	t.Run("calls return and fulfills with undefined", func(t *testing.T) {
		got := runWithBuiltins(t, proto+
			`var log = []; `+
			`var it = { return(){ log.push("return"); return {done:true, value:42}; } }; `+
			`var p = D.call(it); `+
			`log.push(p instanceof Promise); `+
			`p.then(v => log.push("fulfilled:" + v));`,
			`log.join(",")`)
		if want := "return,true,fulfilled:undefined"; got != want {
			t.Errorf("log = %q, want %q", got, want)
		}
	})

	t.Run("absent return resolves undefined", func(t *testing.T) {
		got := runWithBuiltins(t, proto+
			`var log = []; D.call({}).then(v => log.push("f:" + v));`, `log.join(",")`)
		if want := "f:undefined"; got != want {
			t.Errorf("log = %q, want %q", got, want)
		}
	})

	t.Run("throwing return getter rejects", func(t *testing.T) {
		got := runWithBuiltins(t, proto+
			`var log = []; `+
			`var it = { get return(){ throw "boom"; } }; `+
			`var p; try { p = D.call(it); log.push("no-sync-throw"); } catch (e) { log.push("SYNC:" + e); } `+
			`if (p) p.then(() => log.push("f"), e => log.push("r:" + e));`, `log.join(",")`)
		if want := "no-sync-throw,r:boom"; got != want {
			t.Errorf("log = %q, want %q", got, want)
		}
	})

	t.Run("throwing return rejects", func(t *testing.T) {
		got := runWithBuiltins(t, proto+
			`var log = []; `+
			`var it = { return(){ throw "bang"; } }; `+
			`var p; try { p = D.call(it); log.push("no-sync-throw"); } catch (e) { log.push("SYNC:" + e); } `+
			`if (p) p.then(() => log.push("f"), e => log.push("r:" + e));`, `log.join(",")`)
		if want := "no-sync-throw,r:bang"; got != want {
			t.Errorf("log = %q, want %q", got, want)
		}
	})

	t.Run("rejected return result rejects", func(t *testing.T) {
		got := runWithBuiltins(t, proto+
			`var log = []; `+
			`var it = { return(){ return Promise.reject("late"); } }; `+
			`D.call(it).then(() => log.push("f"), e => log.push("r:" + e));`, `log.join(",")`)
		if want := "r:late"; got != want {
			t.Errorf("log = %q, want %q", got, want)
		}
	})
}
