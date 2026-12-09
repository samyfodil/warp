package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// recv.filter / some / every / findIndex (cb[, t]) compile to an indexed loop behind OpArrayMethodGuard like forEach
// (compiler/arraymethod.go): holes skipped by filter, some and every and read by findIndex, the length read once, the
// element defined into filter's result as read before the call, a callback reassigning its parameters changing
// nothing, thisArg, TypeErrors, and filter's ArraySpeciesCreate: an own or patched constructor, a patched @@species
// and a subclass all take the ordinary call. Each row runs in a fresh realm, in a function the native tier compiles.
func TestArrayPredicateInline(t *testing.T) {
	cases := []tierStringCase{
		{"FL1", `return [1,2,3,4].filter(function(x){ return x%2 }).join()`, "1,3"},
		{"FL2", `var r=[]; var f=[1,,3].filter(function(x,i){ r.push(i); return true }); return r.join()+'|'+f.length+'|'+f.join()`, "0,2|2|1,3"},
		{"FL3", `return [1,2].filter(function(x){ return x===this.k }, {k:2}).join()`, "2"},
		{"FL4", `var a=[1,2,3]; return a.filter(function(x,i){ a[i]=9; return true }).join()`, "1,2,3"},
		{"FL5", `return [1,2].filter(function(x,i,o){ x=7; i=9; o=null; return true }).join()`, "1,2"},
		{"FL6", `var a=[1,2]; return a.filter(function(x){ a.push(3); return true }).join()+'|'+a.length`, "1,2|4"},
		{"FL7", `try { [1].filter(null) } catch(e) { return e.constructor.name }`, "TypeError"},
		{"FL8", `var a=[1]; var f=a.filter(function(){ return true }); return (f!==a)+','+Array.isArray(f)+','+(Object.getPrototypeOf(f)===Array.prototype)`, "true,true,true"},
		{"FL9", `var a=[1,2,3]; a.constructor={}; a.constructor[Symbol.species]=function(n){ this.tag='S' }; var f=a.filter(function(){ return true }); return f.tag+f[2]`, "S3"},
		{"FL10", `Array.prototype.constructor={[Symbol.species]: function(n){ this.tag='C' }}; return [1].filter(function(){ return 1 }).tag`, "C"},
		{"FL11", `Object.defineProperty(Array, Symbol.species, {get(){ return function(n){ this.tag='Q' } }, configurable:true}); return [1].filter(function(){ return 1 }).tag`, "Q"},
		{"FL12", `class B extends Array {} var b=new B(); b.push(1,2); var f=b.filter(function(){ return true }); return (f instanceof B)+','+f.length`, "true,2"},
		{"FL13", `Array.prototype.filter=function(){ return 'P' }; return [1].filter(function(){})`, "P"},
		{"FL14", `return [0,1,'',2,null,3].filter(function(x){ return x }).join()`, "1,2,3"},
		{"FL15", `var a=[1,2,3,4]; return a.filter(function(x){ a.length=2; return true }).join()`, "1,2"},
		{"FL16", `try { [1,2].filter(function(x){ if (x===2) throw 'T'; return true }) } catch(e) { return e }`, "T"},
		{"FL17", `var s=0; for (var i=0;i<200;i++) s+=[i,i+1,i+2].filter(function(x){ return x%2===0 }).length; return s`, "300"},
		{"FL18", `return Array.prototype.filter.call({0:'a',1:'b',length:2}, function(){ return true }).join()`, "a,b"},
		{"FL19", `Array.prototype[1]='P'; var f=[0,,2].filter(function(){ return true }); delete Array.prototype[1]; return f.join()`, "0,P,2"},
		{"SO1", `return [1,2,3].some(function(x){ return x>2 })+','+[1,2,3].some(function(x){ return x>5 })`, "true,false"},
		{"SO2", `var n=0; [1,2,3].some(function(x){ n++; return x===2 }); return n`, "2"},
		{"SO3", `var n=0; [,1,,].some(function(){ n++ }); return n`, "1"},
		{"SO4", `return [].some(function(){ return true })+','+[].every(function(){ return false })`, "false,true"},
		{"SO5", `return typeof [1].some(function(){ return 'yes' })+','+typeof [1].every(function(){ return 'yes' })`, "boolean,boolean"},
		{"SO6", `try { [1].some({}) } catch(e) { return e.constructor.name }`, "TypeError"},
		{"SO7", `var a=[1,2]; a.some=function(){ return 'own' }; return a.some(function(){})`, "own"},
		{"EV1", `return [1,2,3].every(function(x){ return x>0 })+','+[1,2,3].every(function(x){ return x>1 })`, "true,false"},
		{"EV2", `var n=0; [1,0,3].every(function(x){ n++; return x }); return n`, "2"},
		{"EV3", `return [1].every(function(){ return this.ok }, {ok:1})`, "true"},
		{"EV4", `try { [1].every() } catch(e) { return e.constructor.name }`, "TypeError"},
		{"EV5", `var n=0; [1,,3].every(function(){ n++; return true }); return n`, "2"},
		{"FI1", `return [5,6,7].findIndex(function(x){ return x===6 })+','+[5,6,7].findIndex(function(x){ return x===9 })`, "1,-1"},
		{"FI2", `var r=[]; [1,,3].findIndex(function(x,i){ r.push(i+':'+x) }); return r.join()`, "0:1,1:undefined,2:3"},
		{"FI3", `return [5,6].findIndex(function(x,i){ i=40; return x===6 })`, "1"},
		{"FI4", `return [5,6].find(function(x){ x=0; return true })`, "5"},
		{"FI5", `return [1].findIndex(function(){ return this.t }, {t:1})`, "0"},
		{"FI6", `try { [1].findIndex('f') } catch(e) { return e.constructor.name }`, "TypeError"},
		{"FI7", `Array.prototype.findIndex=function(){ return 'P' }; return [1].findIndex(function(){})`, "P"},
	}
	for i := range cases {
		cases[i].src = "(function(){ " + cases[i].src + " })()"
	}
	runTierStringCases(t, cases)
}

// TestArrayPredicateInlineFires: on the native tier none of filter, some, every and findIndex reaches the Go host
// method on a pristine Array.
//
// Ablate: make arrayMethodCall decline the four; each call is the host method's.
func TestArrayPredicateInlineFires(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `(function(){ var s=0;
  for (var i=0;i<300;i++) {
    var a=[i,i+1,i+2,i+3];
    s+=a.filter(function(x){ return x%2 }).length;
    if (a.some(function(x){ return x%3===0 })) s++;
    if (a.every(function(x){ return x>=0 })) s++;
    s+=a.findIndex(function(x){ return x%4===0 });
  }
  return s })()`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "1650"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	host := 0
	for k, c := range v.HandoffCensus() {
		for _, m := range []string{" filter ", " some ", " every ", " findIndex "} {
			if strings.Contains(k, m) {
				host += c
			}
		}
	}
	if host > 8 {
		t.Errorf("%d of 1200 calls reached the host methods", host)
	}
}
