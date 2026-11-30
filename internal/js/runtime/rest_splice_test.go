package runtime

import "testing"

// A function with a plain `...rest` parameter splices like any other: the leading parameters bind to
// the first arguments and the rest name to a fresh array of the others (compileSplicedCall). Every row
// is node's value on every tier; a destructured rest is still refused.
func TestRestParameterSplices(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"R1 breadth", `(function(){ function sum(a,...r){ var t=a; for(var j=0;j<r.length;j=j+1){ t=t+r[j]; } return t; } var s=0; for(var i=0;i<500;i=i+1){ s=s+sum(i,1,2); } return s })()`, "126250"},
		{"R2 no extras", `(function(){ var f=function(a,...r){ return r.length+':'+Array.isArray(r) }; return f(1) })()`, "0:true"},
		{"R3 many extras", `(function(){ var f=function(...r){ return r.join('/') }; return f(1,2,3,4,5,6,7) })()`, "1/2/3/4/5/6/7"},
		{"R4 fresh each call", `(function(){ var keep=[]; var f=function(...r){ keep.push(r); return r.length }; f(1); f(2); return (keep[0]!==keep[1])+':'+keep[0][0]+keep[1][0] })()`, "true:12"},
		{"R5 mutate rest", `(function(){ var f=function(a,...r){ r.push(9); r[0]=7; return r.join(',') }; return f(0,1,2) })()`, "7,2,9"},
		{"R6 rest vs var collision", `(function(){ var f=function(...r){ var r2=r.length; return r2 }; return f(1,2) })()`, "2"},
		{"R7 destructured rest refused", `(function(){ var f=function(a,...[b,c]){ return a+b+c }; return f(1,2,3) })()`, "6"},
		{"R8 funcdecl rest", `(function(){ function g(x,...ys){ return x*ys.length } var t=0; for (var i=0;i<10;i++) t+=g(i,0,0,0); return t })()`, "135"},
		{"R9 rest in IIFE", `(function(){ return (function(a,...r){ return a+r.length })(1,2,3) })()`, "3"},
		{"R10 arrow rest", `(function(){ var f=(...r)=>r.reduce((p,q)=>p+q,0); return f(1,2,3) })()`, "6"},
		{"R11 rest with loop var", `(function(){ var f=function(n,...r){ var s=0; for(var k=0;k<n;k++) s+=r[k%r.length]; return s }; return f(5,1,2) })()`, "7"},
		{"R12 rest not array proto patched", `(function(){ var f=function(...r){ return Object.getPrototypeOf(r)===Array.prototype }; return f(1) })()`, "true"},
		{"R13 rest length only", `(function(){ var f=function(...r){ return r.length }; var s=0; for(var i=0;i<100;i++) s+=f(i,i); return s })()`, "200"},
	})
}

func TestRestParameterCalleeLeavesNoFunction(t *testing.T) {
	src := `(function(){ function sum(a,...r){ var t=a; for(var j=0;j<r.length;j=j+1){ t=t+r[j]; } return t; } var s=0; for(var i=0;i<5;i=i+1){ s=s+sum(i,1,2); } return s; })()`
	for _, f := range compileProgram(t, src).Funcs {
		if f.Name == "sum" {
			t.Fatalf("sum still compiled as a function")
		}
	}
}
