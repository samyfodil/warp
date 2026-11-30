package runtime

// A spliced body (splicelocal.go spliceBodyWith) compiles in the caller's funcCompiler, so every fact the
// caller keeps by name and every register it writes implicitly must be shielded from the body:
//
//   - the body's statements must not write the script's completion value (`if ((function(){ 7; })()) {}`
//     completes with undefined);
//   - a parameter named like the caller's constant-trip unroll counter must not read the unrolled constant.
//
// Every `want` is node v23.11.1's, each row in a fresh context.

import "testing"

func TestSpliceBodyShieldsTheCaller(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"iife_completion", `if ((function(){ 7; })()) {}`, "undefined"},
		{"iife_completion_loop", `var n=0; for(var k=0;k<3;k++){ if((function(){ 7; })()){ n++; } }`, "undefined"},
		{"iife_completion_kept", `var r; r = (function(){ 7; return 8; })();`, "8"},
		{"reduce_param_vs_unroll", `(function(){ function f(i, x){ return i + x; } var a=[100]; var s=0; for(var k=0;k<600;k++){ for(var i=0;i<4;i++){ s=s+a.reduce(f, 0); } } return s; })()`, "240000"},
		{"closure_param_vs_unroll", `(function(){ var f=function(i){ return i+1; }; var keep=f; var s=0; for(var k=0;k<600;k++){ for(var i=0;i<4;i++){ s=s+f(100); } } return s; })()`, "242400"},
		{"splice_local_param_vs_unroll", `(function(){ var s=0; for(var k=0;k<600;k++){ for(var i=0;i<4;i++){ var g=function(i){ return i*2; }; s=s+g(50); } } return s; })()`, "240000"},
	})
}
