package runtime

import "testing"

// TestStackFrameNames: a stack line names its frame as V8's SerializeJSStackFrame does (the receiver's
// type, the property the function was called through, "new" for a [[Construct]], "eval" for eval
// code), and a CallSite answers as V8's CallSiteInfo does, a strict frame and every frame below it
// keeping its receiver and function to itself. A frame a generator's body calls from reaches the
// generator's frame. The want is node 26's output.
func TestStackFrameNames(t *testing.T) {
	const src = `(() => {
  const out = [];
  const nm = (e, n) => e.stack.split('\n').slice(1, 1 + n).map((l) => {
    l = l.trim().slice(3);
    const i = l.lastIndexOf(' (');
    return i < 0 ? '@' : l.slice(0, i);
  }).join(' < ');
  const top = (n = 1) => nm(new Error(), n + 1).split(' < ').slice(1).join(' < ');
  const sites = () => {
    const o = Error.prepareStackTrace;
    Error.prepareStackTrace = (_, s) => s;
    const s = new Error().stack;
    Error.prepareStackTrace = o;
    return s;
  };
  const here = () => sites()[2];
  const here2 = () => sites()[3];
  const who = (v, recv, f) => v === undefined ? 'u' : v === recv ? 'R' : v === f ? 'F' : v === globalThis ? 'G' : typeof v;
  const info = (s, recv, f) => [s.getTypeName(), s.getMethodName(), s.getFunctionName(), s.isToplevel(), s.isConstructor(), s.isEval(),
    who(s.getThis(), recv), who(s.getFunction(), undefined, f), s.toString().split(' (')[0]].join(',');

  function plain() { return info(here(), undefined, plain); }
  out.push('plain:' + plain());
  const o = { meth() { return info(here(), o, o.meth); } };
  out.push('meth:' + o.meth());
  function st() { 'use strict'; return info(here(), undefined, st); }
  out.push('strict:' + st());
  function strictMid() { 'use strict'; return here2(); }
  function lowerSloppy() { return info(strictMid(), undefined, lowerSloppy); }
  out.push('below-strict:' + lowerSloppy());
  function F() { this.v = info(here(), this, F); }
  out.push('ctor:' + new F().v);
  class K { constructor() { this.v = info(here(), this, K); } }
  out.push('class-ctor:' + new K().v);
  class C2 { m() { return info(here(), this, C2.prototype.m); } static s() { return info(here(), C2, C2.s); } }
  out.push('class-m:' + new C2().m(), 'static:' + C2.s());
  const g = { get x() { return info(here(), g, Object.getOwnPropertyDescriptor(g, 'x').get); } };
  out.push('getter:' + g.x);
  function boxed() { return info(here(), undefined, boxed); }
  out.push('box5:' + boxed.call(5), 'boxstr:' + boxed.call('s'));
  function sp() { 'use strict'; return info(here(), 5, sp); }
  out.push('strict5:' + sp.call(5));
  const px = new Proxy({ pm() { return info(here(), px, undefined); } }, {});
  out.push('proxy:' + px.pm());
  function Mod() {}
  Object.defineProperty(Mod.prototype, 'constructor', { get() { return Mod; } });
  Mod.prototype.run = function run() { return top(); };
  out.push('acc-ctor:' + new Mod().run());
  class FI { x = info(here(), this, undefined); }
  out.push('field:' + new FI().x);
  class SI { static x = info(here(), SI, undefined); static { SI.y = info(here(), SI, undefined); } }
  out.push('static-field:' + SI.x, 'static-block:' + SI.y);
  out.push('eval-named:' + eval('(function ev() { return top(); })()'));
  out.push('eval-top:' + eval('top()'));
  const em = { m() { return eval('top()'); } };
  out.push('eval-in-method:' + em.m());
  const em2 = { m() { return eval('info(here(), em2, undefined)'); } };
  out.push('eval-site:' + em2.m());
  out.push('new-fn:' + new Function('top', 'return top()')(top));
  class Base { constructor() { this.v = top(2); } }
  class Der extends Base { constructor() { super(); } }
  out.push('derived:' + new Der().v);
  out.push('reflect:' + Reflect.construct(function rc() { this.v = top(); }, []).v);
  const mk = () => function inner(other) { const t = {}; Error.captureStackTrace(t, other); return t.stack.split('\n').length; };
  const A = mk(), B = mk();
  out.push('capture-self:' + (A(A) > 1) + ',capture-twin:' + A(B));
  out.push('gen:' + (function* gq() { yield top(); })().next().value);
  let s; (async function aq() { s = top(); })();
  out.push('async:' + s);
  Number.prototype.np = function np() { return top(); };
  out.push('num-recv:' + (5).np());
  delete Number.prototype.np;
  class T { get [Symbol.toStringTag]() { return 'TT'; } m() { return top(); } }
  out.push('tag-accessor:' + new T().m());
  const tagged = { [Symbol.toStringTag]: 'Tg', tm() { return top(); } };
  out.push('tag-data:' + tagged.tm());
  const nul = Object.assign(Object.create(null), { nm() { return top(); } });
  out.push('null-proto:' + nul.nm());
  const arr = [1]; arr.af = function af() { return top(); };
  out.push('array:' + arr.af());
  function holder() {} holder.f = function hf() { return top(); };
  out.push('fn-recv:' + holder.f());
  const al = { orig: function named() { return top(); } }; al.alias = al.orig;
  out.push('ambiguous:' + al.alias());
  const al2 = { x: function named2() { return top(); } };
  out.push('as:' + al2.x());
  return out.join('\n');
})()`
	const want = `plain:,,plain,true,false,false,G,F,plain
meth:Object,meth,meth,false,false,false,R,F,Object.meth
strict:,,st,true,false,false,u,u,st
below-strict:,,lowerSloppy,true,false,false,u,u,lowerSloppy
ctor:,,F,false,true,false,R,F,new F
class-ctor:,,K,false,true,false,u,u,new K
class-m:C2,m,m,false,false,false,u,u,C2.m
static:C2,s,s,false,false,false,u,u,C2.s
getter:Object,x,get x,false,false,false,R,F,get x
box5:Number,,boxed,false,false,false,object,F,Number.boxed
boxstr:String,,boxed,false,false,false,object,F,String.boxed
strict5:Number,,sp,false,false,false,u,u,Number.sp
proxy:Proxy,,pm,false,false,false,R,function,Proxy.pm
acc-ctor:Mod.run
field:FI,,<instance_members_initializer>,false,false,false,u,u,<instance_members_initializer>
static-field:SI,,<static_initializer>,false,false,false,u,u,<static_initializer>
static-block:SI,,<static_initializer>,false,false,false,u,u,<static_initializer>
eval-named:ev (eval at <anonymous>
eval-top:eval (eval at <anonymous>
eval-in-method:eval (eval at m
eval-site:,,eval,true,false,true,G,u,eval
new-fn:eval (eval at <anonymous>
derived:new Base < new Der
reflect:new rc
capture-self:true,capture-twin:1
gen:gq
async:aq
num-recv:Number.np
tag-accessor:T.m
tag-data:Tg.tm
null-proto:Object.nm
array:Array.af
fn-recv:holder.hf [as f]
ambiguous:Object.named
as:Object.named2 [as x]`
	bc, nat := runStringTiers(t, src)
	if d := lineDiff(want, bc); d != "" {
		t.Errorf("bytecode:%s", d)
	}
	if d := lineDiff(want, nat); d != "" {
		t.Errorf("native:%s", d)
	}
}

// TestParkedStrictGeneratorNamesItsFunction: a strict generator parked at a yield keeps the function
// object its frame runs, though nothing else holds it, through every collection taken while it is
// parked: once resumed, a stack trace names its frame by that function.
//
// Ablate: gate markGeneratorFrame's funcObj mark on fn.UsesSuper (object.go).
func TestParkedStrictGeneratorNamesItsFunction(t *testing.T) {
	churn := `for (var qq=0; qq<400; qq++) { var junk = {a:qq, b:[qq,qq+1,qq+2], c:"s"+qq, d:function(){ return qq }}; }`
	src := `(function(){
	   function mk(){ var parked = function*(){ 'use strict'; yield 1; return new Error().stack.split('\n')[1].trim().split(' (')[0] }; return parked(); }
	   var it = mk(); it.next(); ` + churn + ` return it.next().value })() + ""`
	for _, native := range []bool{false, true} {
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		if got := evalStrGCStress(t, src, opts...); got != "at parked" {
			t.Errorf("native=%v: got %q, want %q", native, got, "at parked")
		}
	}
}
