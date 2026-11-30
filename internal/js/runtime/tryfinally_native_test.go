//go:build amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A try/finally's re-raise arm throws the completion pair loaded from the frame; it needs an
// exit-map class or the map builder refuses the whole function and loops inside it stay on bytecode.
// The rows pin every completion that passes through a finally against node on every tier.
func TestTryFinallyCompletionsMatchNode(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"F1 breadth", `(function(){ var s=0; try { for(var i=0;i<1000;i=i+1){ s=s+(i&7); } } finally { s=s+1; } return s })()`, "3501"},
		{"F2 throw through finally", `(function(){ var log=[]; try { try { log.push('t'); throw 'x' } finally { log.push('f') } } catch(e) { log.push('c:'+e) } return log.join(',') })()`, "t,f,c:x"},
		{"F3 finally overrides throw", `(function(){ function f(){ try { throw 'x' } finally { return 'fin' } } return f() })()`, "fin"},
		{"F4 finally throws", `(function(){ try { try { throw 'a' } finally { throw 'b' } } catch(e) { return e } })()`, "b"},
		{"F5 return through finally", `(function(){ function f(){ var r=[]; try { return 'ret' } finally { r.push(1) } } return f() })()`, "ret"},
		{"F6 break through finally", `(function(){ var log=[]; for (var i=0;i<3;i++) { try { if(i==1) break; log.push(i) } finally { log.push('f'+i) } } return log.join(',') })()`, "0,f0,f1"},
		{"F7 continue through finally", `(function(){ var log=[]; for (var i=0;i<3;i++) { try { if(i==1) continue; log.push(i) } finally { log.push('f'+i) } } return log.join(',') })()`, "0,f0,f1,2,f2"},
		{"F8 nested finally", `(function(){ var log=[]; try { try { throw 1 } finally { log.push('in') } } catch(e) { log.push('c') } finally { log.push('out') } return log.join(',') })()`, "in,c,out"},
		{"F9 gc in protected loop", `(function(){ var s=0; try { for (var i=0;i<3000;i++){ var o={v:i}; s+=o.v } } finally { s+=1 } return s })()`, "4498501"},
		{"F10 throw from callee in loop", `(function(){ function g(i){ if(i==500) throw 'at'+i; return i } var s=0, r; try { for(var i=0;i<1000;i++) s+=g(i) } catch(e) { r=e } finally { s=-s } return s+':'+r })()`, "-124750:at500"},
		{"F11 finally-return call", `(function(){ function t(i){ try { return i&7; } finally { i=0; } } var s=0; for(var i=0;i<1000;i=i+1){ s=s+t(i); } return s })()`, "3500"},
		{"F12 throw object with finally", `(function(){ var got; try { try { throw {k:7} } finally { var z=1 } } catch(e) { got=e.k } return got })()`, "7"},
	})
}

func TestTryFinallyFunctionRunsNative(t *testing.T) {
	src := `(function(){ var s=0; try { for(var i=0;i<1000;i=i+1){ s=s+(i&7); } } finally { s=s+1; } return s; })()`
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
