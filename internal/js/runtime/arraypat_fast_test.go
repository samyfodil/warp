//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// A plain array pattern over a genuine Array binds through bindArrayPatFast: under the for-of entry guard each step is
// %ArrayIteratorPrototype%.next's own work inline, with no iterator allocated. These pin that the elided iterator
// behaves as the real one, against node on every tier: a live length read per step, holes read through the prototype,
// `done` sticky, IteratorClose owed by an unexhausted iterator (even if `return` was defined mid-pattern) and not
// after exhaustion or a throw from next()'s [[Get]], and every guard failure falling back to the real protocol.
func TestArrayPatternFastPathMatchesTheProtocol(t *testing.T) {
	runTierStringCases(t, arrayPatCases)
}

// The same patterns in a generator body, which takes the fast path too (a pattern holds no yield),
// give the same answers.
func TestArrayPatternFastPathInAGenerator(t *testing.T) {
	var cases []tierStringCase
	for _, c := range arrayPatCases {
		src := strings.Replace(c.src, "return run(function(){ ", "return run(function(){ return (function*(){ ", 1)
		src = strings.Replace(src, " }); })()", " })().next().value }); })()", 1)
		if src == c.src || !strings.Contains(src, "next().value") {
			t.Fatalf("%s: not wrapped", c.name)
		}
		cases = append(cases, tierStringCase{c.name, src, c.want})
	}
	runTierStringCases(t, cases)
	// ...and binds with no iterator there, in a generator and in an async body alike.
	p := compileProgram(t, `var a = [1, 2], s = 0; function* g() { var [p, q] = a; yield p + q; }
		async function f() { let [p, , q] = [a[0], 0, a[1]]; s += p * q; }
		for (var i = 0; i < 20; i++) { s += g().next().value; f(); } s`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetIterator || op == bytecode.OpIterStep {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n != 0 {
		t.Fatalf("native %q, bytecode %q, %d iterator steps", got, want, n)
	}
}

var arrayPatCases = []tierStringCase{
	{"D1 basic", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var [p,q] = [1,2]; return p+','+q }); })()`, "r:1,2"},
	{"D2 short source", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var [p,q,r] = [1]; return [p,q,r].join('/') }); })()`, "r:1//"},
	{"D3 elision", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var [,b,,d] = [1,2,3,4,5]; return b+','+d }); })()`, "r:2,4"},
	{"D4 swap", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var a=1,b=2; for (var i=0;i<3;i++) [a,b] = [b,a]; return a+','+b }); })()`, "r:2,1"},
	{"D5 hole reads proto", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ Array.prototype[1]='P'; try { var [a,b,c] = [1,,3]; return [a,b,c].join('/') } finally { delete Array.prototype[1] } }); })()`, "r:1/P/3"},
	{"D6 return defined in hole getter", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ Object.defineProperty(Array.prototype,1,{get(){ AIP.return=R('C'); return 9 },configurable:true}); try { var [a,b] = [1,,3]; log.push(a+','+b); return 'end' } finally { delete Array.prototype[1]; delete AIP.return } }); })()`, "C;caught:TypeError"},
	{"D7 getter defines return then exhausted", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ Object.defineProperty(Array.prototype,0,{get(){ AIP.return=R('C'); return 9 },configurable:true}); try { var [a,b] = [,]; log.push(a+','+b); return 'end' } finally { delete Array.prototype[0]; delete AIP.return } }); })()`, "caught:TypeError"},
	{"D8 hole getter grows array", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var arr=[1,,3]; Object.defineProperty(Array.prototype,1,{get(){ arr.push(4); return 2 },configurable:true}); try { var [a,b,c,d] = arr; return [a,b,c,d].join('/') } finally { delete Array.prototype[1] } }); })()`, "r:1/2/3/4"},
	{"D9 hole getter shrinks", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var arr=[1,,3]; Object.defineProperty(Array.prototype,1,{get(){ arr.length=1; return 2 },configurable:true}); try { var [a,b,c] = arr; return [a,b,c].join('/') } finally { delete Array.prototype[1] } }); })()`, "r:1/2/"},
	{"D10 hole getter throws no close", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ Object.defineProperty(Array.prototype,0,{get(){ AIP.return=R('C'); throw 'g' },configurable:true}); try { var [a] = [,]; return 'no' } finally { delete Array.prototype[0]; delete AIP.return } }); })()`, "caught:g"},
	{"D11 string source", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var [a,b] = 'xy'; return a+b }); })()`, "r:xy"},
	{"D12 own iterator", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var arr=[1,2]; arr[Symbol.iterator]=function*(){ yield 7; yield 8 }; var [a,b] = arr; return a+','+b }); })()`, "r:7,8"},
	{"D13 patched proto iterator", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var s=Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator]=function*(){ yield 5 }; try { var [a,b] = [1,2]; return a+','+b } finally { Array.prototype[Symbol.iterator]=s } }); })()`, "r:5,undefined"},
	{"D14 subclass", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ class A extends Array {}; var arr=new A(); arr.push(1,2); var [a,b] = arr; return a+','+b }); })()`, "r:1,2"},
	{"D15 for-of pattern head", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var s=0; for (var [x,y] of [[1,2],[3,4]]) s += x*y; return s }); })()`, "r:14"},
	{"D16 let decl in loop", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var s=0; for (var i=0;i<3;i++) { let [x,y] = [i,i+1]; s += x*y } return s }); })()`, "r:8"},
	{"D17 return defined before", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ AIP.return=R('C'); try { var [a] = [1,2]; return 'r'+a } finally { delete AIP.return } }); })()`, "C;r:r1"},
	{"D18 exact length no close before latch", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var [a,b] = [1,2]; AIP.return=R('C'); try { return a+b } finally { delete AIP.return } }); })()`, "r:3"},
	{"D19 next patched", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var n=AIP.next; AIP.next=function(){ log.push('N'); return n.call(this) }; try { var [a] = [1]; return a } finally { AIP.next=n } }); })()`, "N;r:1"},
	{"D20 sparse big index", `(function(){ var AIP=Object.getPrototypeOf([][Symbol.iterator]()), IP=Object.getPrototypeOf(AIP), log=[]; function R(t){ return function(){ log.push(t); return {}; }; } function run(f){ try{ log.push("r:"+f()); }catch(e){ log.push("caught:"+(e instanceof Error?e.name:e)); } return log.join(";"); } return run(function(){ var arr=[]; arr[5]=6; var [a,,,,,f] = arr; return a+','+f }); })()`, "r:undefined,6"},
}

// The pattern's function must stay native: nothing in it may be a service exit that bails the lowering.
func TestArrayPatternFastPathStaysNative(t *testing.T) {
	for _, src := range []string{
		`(function(){ var a=[0,0,0,0]; var s=0; for(var i=0;i<200;i=i+1){ a[0]=i&7; var [p,q]=a; s=s+p+q; } return s; })()`,
		`(function(){ var a=1,b=2; for (var i=0;i<3;i++) [a,b] = [b,a]; return a*10+b; })()`,
	} {
		p := compileProgram(t, src)
		v := New(mem.New(1<<24, 1<<18), WithNative())
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		runAllBaseline(t, v, p)
	}
}
