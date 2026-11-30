package runtime

// Tests for Promises and async/await (one VM loop, no goroutine). Async effects land in microtasks
// drained by Run AFTER the main frame, so the return value can't observe them — instead a `log(n)`
// host function records a sequence of numbers, and each test asserts the order/values it produced.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runAsyncLog runs src with the builtins installed plus a global `log(n)` that appends n to a
// recorded sequence, then returns that sequence (after the microtask queue has drained in Run).
func runAsyncLog(t *testing.T, src string) []float64 {
	t.Helper()
	v := loadVM(t, mem.New(1<<20, 1<<16), src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	var seq []float64
	fn, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		seq = append(seq, vm.ToNumber(arg(args, 0)))
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("log", fn); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run(%q): %v", src, err)
	}
	return seq
}

func eqSeq(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPromiseAndAsync(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []float64
	}{
		{"resolve then", `Promise.resolve(5).then(v => log(v));`, []float64{5}},
		{"reject catch", `Promise.reject(9).catch(e => log(e));`, []float64{9}},
		{"microtask after sync", `Promise.resolve().then(() => log(2)); log(1);`, []float64{1, 2}},
		{"then chain transforms", `Promise.resolve(1).then(v => v + 1).then(v => log(v));`, []float64{2}},
		{"then returning promise is adopted", `Promise.resolve(1).then(() => Promise.resolve(4)).then(v => log(v));`, []float64{4}},
		{"executor resolve", `new Promise(res => res(11)).then(v => log(v));`, []float64{11}},
		{"executor reject", `new Promise((_, rej) => rej(12)).catch(e => log(e));`, []float64{12}},
		{"executor throw rejects", `new Promise(() => { throw 13; }).catch(e => log(e));`, []float64{13}},

		{"async returns value", `async function f() { return 5; } f().then(v => log(v));`, []float64{5}},
		{"async return promise adopted", `async function f() { return Promise.resolve(8); } f().then(v => log(v));`, []float64{8}},
		{"await defers to microtask", `async function f() { log(1); log(await 2); log(3); } f(); log(0);`, []float64{1, 0, 2, 3}},
		{"await a promise", `async function f() { log(await Promise.resolve(7)); } f();`, []float64{7}},
		{"await chains values", `async function f() { var a = await 1; var b = await (a + 1); log(b); } f();`, []float64{2}},
		{"rejected await rejects result (no catch runs)", `async function f() { await Promise.reject(3); log(99); } f().catch(e => log(e));`, []float64{3}},
		{"two awaits interleave", `async function a() { log(1); await 0; log(3); } async function b() { log(2); await 0; log(4); } a(); b();`, []float64{1, 2, 3, 4}},
		{"async arrow", `var f = async () => await 6; f().then(v => log(v));`, []float64{6}},
		{"async object method", `var o = { async m() { return await 7; } }; o.m().then(v => log(v));`, []float64{7}},
		{"async class method", `class C { async m() { return await 8; } } new C().m().then(v => log(v));`, []float64{8}},
		{"async method uses this", `class C { constructor() { this.x = 9; } async m() { return await this.x; } } new C().m().then(v => log(v));`, []float64{9}},
		{"async static method", `class C { static async m() { return await 10; } } C.m().then(v => log(v));`, []float64{10}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runAsyncLog(t, tc.src)
			if !eqSeq(got, tc.want) {
				t.Errorf("run(%q) logged %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

func TestPromiseShape(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"Promise is a function", `typeof Promise === "function"`, true},
		{"resolve returns object", `typeof Promise.resolve(1) === "object"`, true},
		{"instance has then", `typeof Promise.resolve(1).then === "function"`, true},
		{"instance has catch", `typeof Promise.resolve(1).catch === "function"`, true},
		{"async function call returns a promise", `(async function(){})() instanceof Promise`, true},
		{"new Promise is a promise", `new Promise(r => r()) instanceof Promise`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestPromiseThenableAndGlobalThis(t *testing.T) {
	seqCases := []struct {
		name string
		src  string
		want []float64
	}{
		{"await generic thenable", `var t = { then(res) { res(42); } }; async function f() { log(await t); } f();`, []float64{42}},
		{"resolve adopts thenable", `var t = { then(res) { res(5); } }; Promise.resolve(t).then(v => log(v));`, []float64{5}},
		{"thenable that rejects", `var t = { then(res, rej) { rej(7); } }; async function f() { await t; log(99); } f().catch(e => log(e));`, []float64{7}},
	}
	for _, tc := range seqCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runAsyncLog(t, tc.src); !eqSeq(got, tc.want) {
				t.Errorf("run(%q) logged %v, want %v", tc.src, got, tc.want)
			}
		})
	}
	boolCases := []struct {
		name string
		src  string
		want bool
	}{
		{"globalThis is an object", `typeof globalThis === "object"`, true},
		{"globalThis sees globals", `var zzz = 5; globalThis.zzz === 5`, true},
		{"hasOwnProperty on globalThis", `Object.prototype.hasOwnProperty.call(globalThis, "Object")`, true},
	}
	for _, tc := range boolCases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestAsyncGenerator(t *testing.T) {
	seqCases := []struct {
		name string
		src  string
		want []float64
	}{
		{"yield sequence", `async function* g(){ yield 1; yield 2; } var it = g(); it.next().then(r => { log(r.value); return it.next(); }).then(r => log(r.value));`, []float64{1, 2}},
		{"done after exhaustion", `async function* g(){ yield 1; } var it = g(); it.next().then(r => { log(r.value); return it.next(); }).then(r => log(r.done ? 100 : 200));`, []float64{1, 100}},
		{"await inside", `async function* g(){ var x = await 5; yield x; } g().next().then(r => log(r.value));`, []float64{5}},
		{"yield of await", `async function* g(){ yield await 1; yield await 2; } var it = g(); it.next().then(r => { log(r.value); return it.next(); }).then(r => log(r.value));`, []float64{1, 2}},
		{"queued nexts", `async function* g(){ yield 1; yield 2; } var it = g(); it.next().then(r => log(r.value)); it.next().then(r => log(r.value));`, []float64{1, 2}},
		{"async gen method", `class C { async *g(){ yield 7; } } new C().g().next().then(r => log(r.value));`, []float64{7}},
		{"await between yields", `async function* g(){ yield 1; await 0; yield 2; } var it = g(); it.next().then(r => { log(r.value); return it.next(); }).then(r => log(r.value));`, []float64{1, 2}},
		{"return completes", `async function* g(){ yield 1; return; yield 2; } var it = g(); it.next().then(r => { log(r.value); return it.next(); }).then(r => log(r.done ? 9 : r.value));`, []float64{1, 9}},
	}
	for _, tc := range seqCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runAsyncLog(t, tc.src); !eqSeq(got, tc.want) {
				t.Errorf("run(%q) logged %v, want %v", tc.src, got, tc.want)
			}
		})
	}
	boolCases := []struct {
		name string
		src  string
		want bool
	}{
		{"next returns a promise", `(async function*(){})().next() instanceof Promise`, true},
		{"has @@asyncIterator", `typeof (async function*(){})()[Symbol.asyncIterator] === "function"`, true},
		{"asyncIterator returns self", `var g = (async function*(){})(); g[Symbol.asyncIterator]() === g`, true},
	}
	for _, tc := range boolCases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestForAwaitOf(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []float64
	}{
		{"for-await over array", `async function f(){ for await (var x of [1,2,3]) log(x); } f();`, []float64{1, 2, 3}},
		{"for-await over array of promises", `async function f(){ for await (var x of [Promise.resolve(1), Promise.resolve(2)]) log(x); } f();`, []float64{1, 2}},
		{"for-await over async generator", `async function* g(){ yield 1; yield 2; yield 3; } async function f(){ for await (var x of g()) log(x); } f();`, []float64{1, 2, 3}},
		{"for-await with await in body", `async function* g(){ yield 1; yield 2; } async function f(){ for await (var x of g()) log(await x); } f();`, []float64{1, 2}},
		{"for-await sum then log", `async function* g(){ yield 10; yield 20; } async function f(){ var s = 0; for await (var x of g()) s += x; log(s); } f();`, []float64{30}},
		{"for-await break", `async function* g(){ yield 1; yield 2; yield 3; } async function f(){ for await (var x of g()) { if (x === 2) break; log(x); } } f();`, []float64{1}},
		{"nested async gen via for-await", `async function* g(){ yield 1; yield 2; } async function* h(){ for await (var x of g()) yield x * 10; } async function f(){ for await (var y of h()) log(y); } f();`, []float64{10, 20}},

		// for-await close (AsyncIteratorClose): break runs the async iterator's return() — its result is
		// awaited — and a non-callable / nullish-via-getter / throwing return() behaves per GetMethod.
		{"break awaits return()", `var rc=0; var it={[Symbol.asyncIterator](){return {next(){return Promise.resolve({value:1,done:false})}, return(){rc++; return Promise.resolve({})}}}}; async function f(){ for await (var x of it){break} log(rc); } f();`, []float64{1}},
		{"break with no return method", `var it={[Symbol.asyncIterator](){return {next(){return Promise.resolve({value:1,done:false})}}}}; async function f(){ for await (var x of it){break} log(7); } f();`, []float64{7}},
		{"non-callable return rejects with TypeError", `var it={[Symbol.asyncIterator](){return {next(){return Promise.resolve({value:1,done:false})}, return:5}}}; async function f(){ for await (var x of it){break} log(99); } f().catch(e => log(e instanceof TypeError ? 1 : 0));`, []float64{1}},
		{"return getter invoked once then nullish", `var g=0; var it={[Symbol.asyncIterator](){return {next(){return Promise.resolve({value:1,done:false})}, get return(){g++; return null}}}}; async function f(){ for await (var x of it){break} log(g); } f();`, []float64{1}},
		// return / throw out of a for-await also run AsyncIteratorClose (via the finally handler, await mid-unwind).
		{"return closes", `var rc=0; var it={[Symbol.asyncIterator](){return {next(){return Promise.resolve({value:1,done:false})}, return(){rc++; return Promise.resolve({})}}}}; async function f(){ for await (var x of it){return} } f().then(()=>log(rc));`, []float64{1}},
		{"throw closes, original error wins", `var rc=0; var it={[Symbol.asyncIterator](){return {next(){return Promise.resolve({value:1,done:false})}, return(){rc++; return Promise.resolve({})}}}}; async function f(){ for await (var x of it){throw 5} } f().catch(e=>log(rc*10+e));`, []float64{15}},
		{"throw swallows a throwing return()", `var it={[Symbol.asyncIterator](){return {next(){return Promise.resolve({value:1,done:false})}, return(){throw 9}}}}; async function f(){ for await (var x of it){throw 5} } f().catch(e=>log(e));`, []float64{5}},
		// async-generator yield awaits its operand (AsyncGeneratorYield): a yielded promise is unwrapped.
		{"async gen yields a promise (awaited)", `async function* g(){ yield Promise.resolve(42); yield 7; } async function f(){ for await (var x of g()) log(x); } f();`, []float64{42, 7}},
		// Async-from-Sync: for-await over a sync iterable of promises unwraps each value via the adapter.
		{"for-await sync iterable of promises", `async function f(){ for await (var x of [Promise.resolve(3), Promise.resolve(4)]) log(x); } f();`, []float64{3, 4}},
		// Async/await + promises interleave in the spec order (one tick per await/then).
		{"interleaved ticks", `async function* nums(){ let c=2; while(c>0) yield Promise.resolve(c--); } async function t(){ for await (var n of nums()) log(100+n); } function cd(k){ log(k); if(k>0) Promise.resolve(k-1).then(cd); } t(); cd(4);`, []float64{4, 3, 102, 2, 1, 101, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runAsyncLog(t, tc.src); !eqSeq(got, tc.want) {
				t.Errorf("run(%q) logged %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

func TestAsyncYieldStar(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []float64
	}{
		{"delegate to async gen", `async function* inner(){ yield 1; yield 2; } async function* g(){ yield* inner(); yield 3; } async function f(){ for await (var x of g()) log(x); } f();`, []float64{1, 2, 3}},
		{"delegate to sync array", `async function* g(){ yield* [4, 5]; } async function f(){ for await (var x of g()) log(x); } f();`, []float64{4, 5}},
		{"delegate value then own", `async function* inner(){ yield 1; } async function* g(){ yield 0; yield* inner(); yield 2; } async function f(){ for await (var x of g()) log(x); } f();`, []float64{0, 1, 2}},
		{"nested delegation", `async function* a(){ yield 1; } async function* b(){ yield* a(); yield 2; } async function* c(){ yield* b(); yield 3; } async function f(){ for await (var x of c()) log(x); } f();`, []float64{1, 2, 3}},
		{"delegate with await inside inner", `async function* inner(){ yield await 7; yield await 8; } async function* g(){ yield* inner(); } async function f(){ for await (var x of g()) log(x); } f();`, []float64{7, 8}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runAsyncLog(t, tc.src); !eqSeq(got, tc.want) {
				t.Errorf("run(%q) logged %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

func TestTryInSuspendableFrames(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []float64
	}{
		// generator: throw after resume caught inside the try; gen.throw injected at the yield.
		{"gen try-catch throw after yield", `function* g(){ try { yield 1; throw 5; } catch(e) { log(e); } yield 2; } var it = g(); it.next(); it.next(); it.next();`, []float64{5}},
		{"gen.throw caught", `function* g(){ try { yield 1; } catch(e) { log(e); yield 9; } } var it = g(); it.next(); it.throw(7);`, []float64{7}},
		{"gen.throw resumes to yield", `function* g(){ try { yield 1; } catch(e) { yield e + 1; } } var it = g(); it.next(); log(it.throw(7).value);`, []float64{8}},
		{"gen.throw uncaught propagates", `function* g(){ yield 1; } var it = g(); it.next(); var caught = 0; try { it.throw(3); } catch(e) { caught = e; } log(caught);`, []float64{3}},
		{"gen nested try", `function* g(){ try { try { yield 1; throw 2; } catch(e) { log(e); throw 3; } } catch(e) { log(e); } } var it = g(); it.next(); it.next();`, []float64{2, 3}},

		// async: try/catch around await; an await rejection is caught.
		{"async try-catch await reject", `async function f(){ try { await Promise.reject(4); } catch(e) { log(e); } } f();`, []float64{4}},
		{"async try-catch await ok then throw", `async function f(){ try { var x = await 1; log(x); throw 6; } catch(e) { log(e); } } f();`, []float64{1, 6}},
		{"async catch then continue", `async function f(){ var s = 0; try { s = await Promise.reject(10); } catch(e) { s = e; } log(s + 1); } f();`, []float64{11}},
		{"async rejection rethrows out of catch-less try", `async function f(){ await Promise.reject(2); } f().catch(e => log(e));`, []float64{2}},

		// async generator: try/catch around yield/await.
		{"async-gen try-catch await reject", `async function* g(){ try { await Promise.reject(8); } catch(e) { yield e; } } async function f(){ for await (var x of g()) log(x); } f();`, []float64{8}},
		{"async-gen catch keeps yielding", `async function* g(){ try { yield 1; await Promise.reject(2); yield 99; } catch(e) { yield e; } yield 3; } async function f(){ for await (var x of g()) log(x); } f();`, []float64{1, 2, 3}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runAsyncLog(t, tc.src); !eqSeq(got, tc.want) {
				t.Errorf("run(%q) logged %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

func TestTryFinally(t *testing.T) {
	boolCases := []struct {
		name string
		src  string
		want bool
	}{
		{"finally runs normal", `var s=""; (function(){ try { s+="t"; } finally { s+="f"; } })(); s==="tf"`, true},
		{"finally on throw, rethrows", `var s=""; try { (function(){ try { s+="t"; throw 1; } finally { s+="f"; } })(); } catch(e){ s+="c"+e; } s==="tfc1"`, true},
		{"finally runs before return, value kept", `var s=""; function f(){ try { s+="t"; return 1; } finally { s+="f"; } } var r=f(); s==="tf" && r===1`, true},
		{"finally return overrides", `function f(){ try { return 1; } finally { return 2; } } f()===2`, true},
		{"finally throw overrides", `var c=0; try { (function(){ try { throw 1; } finally { throw 2; } })(); } catch(e){ c=e; } c===2`, true},
		{"try-catch-finally catch runs", `var s=""; (function(){ try { throw 1; } catch(e){ s+="c"; } finally { s+="f"; } })(); s==="cf"`, true},
		{"catch returns, finally still runs", `var s=""; function f(){ try { throw 1; } catch(e){ s+="c"; return 5; } finally { s+="f"; } } var r=f(); s==="cf" && r===5`, true},
		{"throw in catch caught by finally rethrow", `var c=0; try { (function(){ try { throw 1; } catch(e){ throw 2; } finally { } })(); } catch(e){ c=e; } c===2`, true},
		{"nested finally both run", `var s=""; (function(){ try { try { s+="a"; throw 1; } finally { s+="b"; } } catch(e){ s+="c"; } finally { s+="d"; } })(); s==="abcd"`, true},
		{"uncaught throw propagates after finally", `var caught=0; function f(){ try { throw 7; } finally { } } try { f(); } catch(e){ caught=e; } caught===7`, true},
		{"return value captured before finally mutates local", `function f(){ var x=1; try { return x; } finally { x=99; } } f()===1`, true},
		{"finally runs exactly once on return", `var n=0; function f(){ try { return 1; } finally { n++; } } f(); n===1`, true},
		{"nested return through two finallies", `var s=""; function f(){ try { try { return 1; } finally { s+="i"; } } finally { s+="o"; } } var r=f(); s==="io" && r===1`, true},
	}
	for _, tc := range boolCases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
	seqCases := []struct {
		name string
		src  string
		want []float64
	}{
		{"finally in generator runs at completion", `function* g(){ try { yield 1; yield 2; } finally { log(99); } } var it=g(); it.next(); it.next(); it.next();`, []float64{99}},
		{"finally in async after await", `async function f(){ try { await 1; log(1); } finally { log(2); } } f();`, []float64{1, 2}},
		{"finally on await rejection rethrows", `async function f(){ try { await Promise.reject(5); } finally { log(9); } } f().catch(e=>log(e));`, []float64{9, 5}},
		{"async finally swallows via catch", `async function f(){ try { try { await Promise.reject(3); } finally { log(8); } } catch(e){ log(e); } } f();`, []float64{8, 3}},
	}
	for _, tc := range seqCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runAsyncLog(t, tc.src); !eqSeq(got, tc.want) {
				t.Errorf("run(%q) logged %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

func TestFancyCatchBindings(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"binding-less catch", `var s=""; try { throw 1; } catch { s="caught"; } s==="caught"`, true},
		{"binding-less ignores value", `var ok=false; try { throw 9; } catch { ok=true; } ok`, true},
		{"object destructuring catch", `var m=0; try { throw {code: 42}; } catch ({code}) { m=code; } m===42`, true},
		{"object destructuring multiple", `var a=0,b=0; try { throw {x: 1, y: 2}; } catch ({x, y}) { a=x; b=y; } a*10+b===12`, true},
		{"array destructuring catch", `var f=0; try { throw [7, 8]; } catch ([a, b]) { f=a+b; } f===15`, true},
		{"destructuring with default", `var v=0; try { throw {}; } catch ({code = 5}) { v=code; } v===5`, true},
		{"nested destructuring catch", `var n=0; try { throw {e: {msg: 3}}; } catch ({e: {msg}}) { n=msg; } n===3`, true},
		{"binding-less catch with finally", `var s=""; try { try { throw 1; } catch { s+="c"; } finally { s+="f"; } } catch(e){} s==="cf"`, true},
		{"destructuring catch with finally", `var s=""; try { throw {tag: "x"}; } catch ({tag}) { s+=tag; } finally { s+="!"; } s==="x!"`, true},
		{"binding-less rethrow", `var c=0; try { try { throw 5; } catch { throw 6; } } catch(e) { c=e; } c===6`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestGenReturnFinally(t *testing.T) {
	boolCases := []struct {
		name string
		src  string
		want bool
	}{
		{"gen.return runs finally", `var s=""; function* g(){ try { yield 1; } finally { s="f"; } } var it=g(); it.next(); it.return(5); s==="f"`, true},
		{"gen.return value when finally normal", `function* g(){ try { yield 1; } finally {} } var it=g(); it.next(); it.return(5).value===5`, true},
		{"gen.return done flag", `function* g(){ try { yield 1; } finally {} } var it=g(); it.next(); it.return(5).done===true`, true},
		{"finally return overrides gen.return", `function* g(){ try { yield 1; } finally { return 9; } } var it=g(); it.next(); it.return(5).value===9`, true},
		{"gen.return no finally still completes", `function* g(){ yield 1; yield 2; } var it=g(); it.next(); var r=it.return(7); r.value===7 && r.done===true`, true},
		{"gen completed after return", `function* g(){ try { yield 1; } finally {} } var it=g(); it.next(); it.return(5); it.next().done===true`, true},
		{"nested finallies on return", `var s=""; function* g(){ try { try { yield 1; } finally { s+="i"; } } finally { s+="o"; } } var it=g(); it.next(); it.return(0); s==="io"`, true},
	}
	for _, tc := range boolCases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
	seqCases := []struct {
		name string
		src  string
		want []float64
	}{
		{"finally that yields on return keeps going", `function* g(){ try { yield 1; } finally { yield 2; } } var it=g(); it.next(); log(it.return(9).value); log(it.next().value); log(it.next().done?100:0);`, []float64{2, 9, 100}},
	}
	for _, tc := range seqCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runAsyncLog(t, tc.src); !eqSeq(got, tc.want) {
				t.Errorf("run(%q) logged %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

func TestBreakContinueAcrossFinally(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"break runs finally", `var s=""; for (var i=0;i<3;i++){ try { if(i===1) break; s+=i; } finally { s+="f"; } } s==="0ff"`, true},
		{"continue runs finally", `var s=""; for (var i=0;i<3;i++){ try { if(i===1) continue; s+=i; } finally { s+="f"; } } s==="0f"+"f"+"2f"`, true},
		{"break runs nested finallies", `var s=""; outer: for (var i=0;i<2;i++){ try { try { break outer; } finally { s+="i"; } } finally { s+="o"; } } s==="io"`, true},
		{"labeled continue runs finally", `var s=""; L: for (var i=0;i<3;i++){ try { if(i===1) continue L; s+=i; } finally { s+="."; } } s==="0..2."`, true},
		{"break finally with cleanup call", `var n=0; function cl(){ n++; } for (var i=0;i<3;i++){ try { if(i>=1) break; } finally { cl(); } } n===2`, true},
		{"finally runs on break out of while", `var s=""; var i=0; while(true){ try { i++; if(i>2) break; s+="t"; } finally { s+="f"; } } s==="tftff"`, true},
		// a break out of try/catch must not strand the catch handler
		{"break out of try-catch then outer catch works", `var ok=false; for (var i=0;i<2;i++){ try { break; } catch(e){} } try { throw 1; } catch(e){ ok=true; } ok`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestArrayHolesAndTaggedTemplates(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		// array holes (materialized as undefined)
		{"hole length", `[1, , 3].length === 3`, true},
		{"hole reads undefined", `[1, , 3][1] === undefined`, true},
		{"trailing hole length", `[1, 2, ,].length === 3`, true},
		{"leading hole", `[, 5][1] === 5`, true},
		{"holes in spread array", `var a = [1, , ...[3, 4]]; a.length === 4 && a[1] === undefined && a[3] === 4`, true},
		// tagged templates (Go double-quoted so the JS can use backticks)
		{"tag receives cooked array", "function t(s){ return s[0] + \"|\" + s[1]; } t`a${1}b` === \"a|b\"", true},
		{"tag receives exprs", "function t(s, x, y){ return x + y; } t`${3}-${4}` === 7", true},
		{"tag strings length", "function t(s){ return s.length; } t`a${1}b${2}c` === 3", true},
		{"tag raw is an array", "function t(s){ return s.raw[0]; } t`x${0}` === \"x\"", true},
		{"tag this binding", "var o = { f(s){ return this === o; } }; o.f`hi`", true},
		{"no substitutions", "function t(s){ return s[0]; } t`hello` === \"hello\"", true},
		{"interleave cooked and value", "function t(s, x){ return s[0] + x + s[1]; } t`<${42}>` === \"<42>\"", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestComputedSuperAndNewTarget(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		// computed super
		{"computed super method call", `class A { m(){ return 7; } } class B extends A { go(){ var k="m"; return super[k](); } } new B().go()===7`, true},
		{"computed super read", `class A { get x(){ return 9; } } class B extends A { go(){ var k="x"; return super[k]; } } new B().go()===9`, true},
		{"computed super method with arg", `class A { add(a,b){ return a+b; } } class B extends A { go(){ var k="add"; return super[k](3,4); } } new B().go()===7`, true},
		{"computed super write via setter", `var seen=0; class A { set y(v){ seen=v; } } class B extends A { go(){ var k="y"; super[k]=5; } } new B().go(); seen===5`, true},
		{"computed super expr key", `class A { m1(){ return 1; } } class B extends A { go(){ return super["m"+1](); } } new B().go()===1`, true},
		// new.target
		{"new.target in constructor", `class A { constructor(){ this.t = new.target === A; } } new A().t`, true},
		{"new.target undefined on call", `function f(){ return new.target; } f() === undefined`, true},
		{"new.target is the ctor on new", `function F(){ this.t = new.target === F; } new F().t`, true},
		{"new.target in plain function via new", `function F(){ return new.target !== undefined; } new F() instanceof F`, true},
		{"new.target derived is most-derived", `class A { constructor(){ this.t = new.target; } } class B extends A {} new B().t === B`, true},
		{"new.target without super in method", `function f(){ if (new.target) return 1; return 2; } f() === 2`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestBigInt(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"typeof bigint", `typeof 1n === "bigint"`, true},
		{"literal value", `1n === 1n`, true},
		{"add", `1n + 2n === 3n`, true},
		{"sub", `5n - 8n === -3n`, true},
		{"mul", `10n * 10n === 100n`, true},
		{"div truncates", `7n / 2n === 3n`, true},
		{"mod", `7n % 3n === 1n`, true},
		{"pow", `2n ** 10n === 1024n`, true},
		{"unary minus", `-(5n) === -5n`, true},
		{"beyond float precision", `9007199254740992n + 1n === 9007199254740993n`, true},
		{"huge values exact", `(2n ** 100n) + 1n - 1n === 2n ** 100n`, true},
		{"hex literal", `0xFFn === 255n`, true},
		{"binary literal", `0b1010n === 10n`, true},
		{"bit and", `(5n & 3n) === 1n`, true},
		{"bit or", `(5n | 2n) === 7n`, true},
		{"bit xor", `(5n ^ 1n) === 4n`, true},
		{"shift left", `1n << 4n === 16n`, true},
		{"shift right", `256n >> 4n === 16n`, true},
		{"bit not", `~5n === -6n`, true},
		{"compare lt", `1n < 2n`, true},
		{"compare mixed number", `2n > 1 && 1n < 2 && 2n >= 2`, true},
		{"equal mixed number", `1n == 1 && 100n == 100`, true},
		{"strict not equal number", `1n !== 1`, true},
		{"strict equal bigint", `2n === 2n`, true},
		{"zero is falsy", `0n ? false : true`, true},
		{"nonzero truthy", `5n ? true : false`, true},
		{"toString", `(255n).toString() === "255"`, true},
		{"toString radix", `(255n).toString(16) === "ff"`, true},
		{"string concat", `"x" + 5n === "x5"`, true},
		{"BigInt of number", `BigInt(5) === 5n`, true},
		{"BigInt of string", `BigInt("100") === 100n`, true},
		{"BigInt of bool", `BigInt(true) === 1n`, true},
		{"BigInt of hex string", `BigInt("0x10") === 16n`, true},
		{"mixed add throws", `var t=false; try { 1n + 1; } catch(e){ t = e instanceof TypeError; } t`, true},
		{"div by zero throws", `var t=false; try { 1n / 0n; } catch(e){ t = e instanceof RangeError; } t`, true},
		{"BigInt of non-integer throws", `var t=false; try { BigInt(1.5); } catch(e){ t = e instanceof RangeError; } t`, true},
		{"unary plus throws", `var t=false; try { +1n; } catch(e){ t = e instanceof TypeError; } t`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

// TestPromiseCombinators covers Promise.all / race / allSettled (Promise.any is deferred — needs
// AggregateError). Results land via the `log(n)` sequence after the microtask drain.
func TestPromiseCombinators(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []float64
	}{
		{"all order", `Promise.all([1, Promise.resolve(2), 3]).then(function(v){ log(v[0]); log(v[1]); log(v[2]); });`, []float64{1, 2, 3}},
		{"all empty resolves", `Promise.all([]).then(function(v){ log(v.length); });`, []float64{0}},
		{"all rejects on first reject", `Promise.all([1, Promise.reject(7), 3]).then(function(){ log(99); }, function(e){ log(e); });`, []float64{7}},
		{"race first wins", `Promise.race([Promise.resolve(5), 6]).then(function(v){ log(v); });`, []float64{5}},
		{"race rejection", `Promise.race([Promise.reject(8)]).then(function(){ log(99); }, function(e){ log(e); });`, []float64{8}},
		{"allSettled mixed", `Promise.allSettled([1, Promise.reject(2)]).then(function(v){ log(v[0].status==="fulfilled"?v[0].value:-1); log(v[1].status==="rejected"?v[1].reason:-1); });`, []float64{1, 2}},
		{"all non-iterable rejects", `Promise.all(5).then(function(){ log(99); }, function(e){ log(e instanceof TypeError ? 1 : 0); });`, []float64{1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runAsyncLog(t, tc.src); !eqSeq(got, tc.want) {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}
