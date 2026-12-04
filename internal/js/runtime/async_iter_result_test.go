package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// asyncIterResultCases pins the post-Await "is not an Object" test on an async iterator step result: ForIn/OfBody
// Evaluation 7.b-7.c and the same pair in every resumption arm of `yield *` (15.5.5 7.a.ii-iii, 7.b.iii.4-6, 7.c.viii-ix).
//
// The existing object test ran on what next()/throw()/return() returned (vm.iterStep, yieldStarResume in generator.go),
// a promise, always an Object; nothing checked the settled value, so `next: async () => 5` looped forever until mem hit
// its cap. The compiler emits bytecode.OpIterResultCheck on the register the OpYield(await) resumed into, before the
// done/value reads (ForOfStmt head, compileYieldStar). One instruction covers all three yield* arms.
//
// ABLATE: delete the two `fc.e.Emit(bytecode.OpIterResultCheck, ...)` lines in internal/compiler/compiler.go: the rows
// wanting a TypeError from a non-nullish primitive fail with `ENGINE:mem: allocation exceeds memory cap`; the nullish rows
// do not move (reading `.done` off undefined/null throws on its own). The negative rows pin the sync tests, the `yield*`
// no-inner-return pass-through arm (7.c.iv-vi: no object test), the boxed-primitive result and AsyncIteratorClose
// step 6's own OpAsyncCloseCheck.
var asyncIterResultCases = []reportCase{
	// for await: a settled non-Object is a catchable TypeError, not a spin
	{name: "airc_fa_number", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return 5}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_fa_string", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return 's'}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_fa_bool", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return true}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_fa_symbol", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return Symbol('q')}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_fa_bigint", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return 1n}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// The promise need not come from an async function: a hand-built promise and a bare thenable take the same Await.
	{name: "airc_fa_promise_literal", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:function(){return Promise.resolve(5)}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_fa_thenable", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:function(){return {then:function(r){r(5)}}}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// The test is per step: a good first result then a primitive still throws.
	{name: "airc_fa_second_step", want: "a|rej:TypeError",
		src: `var o=''; var n=0; var it={[Symbol.asyncIterator](){return {next:async function(){ n++; return n===1?{done:false,value:'a'}:7 }}}};
		  async function a(){ for await (const x of it){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// A step failure is not a body completion: 7.c throws with `?`, so AsyncIteratorClose does not run and return() is never called.
	{name: "airc_fa_no_close", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return 5}, return:function(){ o+='R'; return {done:true} }}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// The TypeError must be catchable by JS inside the async function and let it run on.
	{name: "airc_fa_caught_inside", want: "CTypeError;end",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return 5}}}};
		  async function a(){ try { for await (const x of it){ o+='x' } } catch(e){ o+='C'+e.constructor.name } return o+';end' }
		  a().then(function(v){$report(v)},function(e){$report('rej:'+e.constructor.name)})`},

	// yield * in an async generator: all three resumption arms
	{name: "airc_ys_next", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return 5}}}};
		  async function* g(){ yield* it }
		  async function a(){ for await (const x of g()){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_ys_throw", want: "1|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return {done:false,value:1}}, throw:async function(){return 7}}}};
		  async function* g(){ yield* it }
		  async function a(){ var i=g(); o+=(await i.next()).value; await i.throw(new Error('b')) }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_ys_return", want: "1|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return {done:false,value:1}}, return:async function(){return 7}}}};
		  async function* g(){ yield* it }
		  async function a(){ var i=g(); o+=(await i.next()).value; var r=await i.return('R'); o+='|N'+r.value }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},

	// NEGATIVE: the no-inner-return pass-through arm (15.5.5 7.c.iv-vi) awaits the forwarded value and returns it with no object test.
	{name: "airc_ys_noreturn_passthru", want: "1|dtruev9|res",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return {done:false,value:1}}}}};
		  async function* g(){ yield* it }
		  async function a(){ var i=g(); o+=(await i.next()).value; var r=await i.return(9); o+='|d'+r.done+'v'+r.value }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_ys_noreturn_passthru_promise", want: "1|dtruev9|res",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return {done:false,value:1}}}}};
		  async function* g(){ yield* it }
		  async function a(){ var i=g(); o+=(await i.next()).value; var r=await i.return(Promise.resolve(9)); o+='|d'+r.done+'v'+r.value }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},

	// NEGATIVE: nullish results were already right, because reading `.done` throws on its own.
	{name: "airc_fa_undefined", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return undefined}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_fa_null", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return null}}}};
		  async function a(){ for await (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},

	// NEGATIVE: every legitimate async-iteration shape still runs
	{name: "airc_ok_async_iter", want: "123|res",
		src: `var o=''; var n=0; var it={[Symbol.asyncIterator](){return {next:async function(){ n++; return n>3?{done:true}:{done:false,value:n} }}}};
		  async function a(){ for await (const x of it){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// Await of a non-thenable object is that object, so an async iterator may return a plain iter-result.
	{name: "airc_ok_plain_obj_next", want: "123|res",
		src: `var o=''; var n=0; var it={[Symbol.asyncIterator](){return {next:function(){ n++; return n>3?{done:true}:{done:false,value:n} }}}};
		  async function a(){ for await (const x of it){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_ok_thenable_obj", want: "123|res",
		src: `var o=''; var n=0; var it={[Symbol.asyncIterator](){return {next:function(){ n++; var r=n>3?{done:true}:{done:false,value:n}; return {then:function(f){f(r)}} }}}};
		  async function a(){ for await (const x of it){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// The test is "is an Object": a boxed Number carrying done/value is a valid iterator result.
	{name: "airc_ok_boxed_result", want: "|res",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){ var b=Object(5); b.done=true; b.value='v'; return b }}}};
		  async function a(){ for await (const x of it){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// A sync iterable under for-await goes through the Async-from-Sync adapter, which builds a fresh iter-result per step.
	{name: "airc_ok_sync_src", want: "123|res",
		src: `var o='';
		  async function a(){ for await (const x of [1,Promise.resolve(2),3]){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_ok_ys_sync", want: "123|res",
		src: `var o=''; async function* g(){ yield* [1,2,3] }
		  async function a(){ for await (const x of g()){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_ok_ys_value", want: "12[R]|res",
		src: `var o=''; var n=0; var it={[Symbol.asyncIterator](){return {next:async function(){ n++; return n>2?{done:true,value:'R'}:{done:false,value:n} }}}};
		  async function* g(){ var v = yield* it; o+='['+v+']' }
		  async function a(){ for await (const x of g()){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// An async generator yields primitives; the result object is built by the generator, so the check must not reach it.
	{name: "airc_ok_asyncgen_yield_prim", want: "12|res",
		src: `var o=''; async function* g(){ yield 1; yield 2 }
		  async function a(){ for await (const x of g()){ o+=x } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},

	// NEGATIVE: the pre-await sync tests and AsyncIteratorClose step 6 are untouched
	{name: "airc_sync_forof_prim", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.iterator](){return {next:function(){return 5}}}};
		  async function a(){ for (const x of it){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	{name: "airc_sync_ys_prim", want: "|rej:TypeError",
		src: `var o=''; var it={[Symbol.iterator](){return {next:function(){return 5}}}};
		  function* g(){ yield* it }
		  async function a(){ for (const x of g()){ o+='x' } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
	// The sibling post-await test on the close path (OpAsyncCloseCheck): neither may swallow the other.
	{name: "airc_close_step6_still", want: "xR|rej:TypeError",
		src: `var o=''; var it={[Symbol.asyncIterator](){return {next:async function(){return {done:false,value:'x'}}, return:async function(){ o+='R'; return 1 }}}};
		  async function a(){ for await (const x of it){ o+=x; break } }
		  a().then(function(){$report(o+'|res')},function(e){$report(o+'|rej:'+e.constructor.name)})`},
}

// TestAsyncIterResultIsObject runs asyncIterResultCases on both tiers.
func TestAsyncIterResultIsObject(t *testing.T) {
	for _, c := range asyncIterResultCases {
		if got := reportOut(t, c.src); got != c.want {
			t.Errorf("%s bytecode: got %q, want %q", c.name, got, c.want)
		}
		if got := reportOut(t, c.src, WithNative()); got != c.want {
			t.Errorf("%s native: got %q, want %q", c.name, got, c.want)
		}
	}
}

// reportOut runs src on one tier (opts) and returns what it handed $report, read after Run() drains
// the microtask queue. A Run() error is folded into the string so the remaining rows still run.
func reportOut(t *testing.T, src string, opts ...Option) string {
	t.Helper()
	p := compileProgram(t, src)
	v := New(mem.New(1<<24, 1<<18), opts...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got := "<never reported>"
	fn, err := v.DefineHostFunc(func(vv *VM, _ value.Value, args []value.Value) (value.Value, error) {
		if a := arg(args, 0); a.IsString() {
			got = vv.strContentBE(a.Ref())
		} else {
			got = a.String()
		}
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatalf("DefineHostFunc: %v", err)
	}
	if err := v.DefineGlobal("$report", fn); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	if _, err := v.Run(); err != nil {
		return "ENGINE:" + err.Error()
	}
	return got
}
