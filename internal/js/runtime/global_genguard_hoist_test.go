//go:build amd64 || arm64

// Regression guard for the global-cache gen-guard hoist (memGlobalGen, hoist.go): a free global or
// namespace resolved in a hot loop, structurally invalidated mid-loop, must deopt correctly.
package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// A free global / namespace resolved in a hot loop, then STRUCTURALLY invalidated mid-loop. Globals
// persist across Runs, so compare native-PGO vs bytecode at the SAME Run index (both accumulate state
// identically). Native Run #2+ is relowered (PGO); with the gen-guard hoisted, an invalidation runs in
// a service (excluded) → dirty → vF=0 → the clone re-resolves.
func TestGlobalGenGuardHoistDeopt(t *testing.T) {
	srcs := []string{
		`(function(){ foo=10; var s=0; for(var i=0;i<1000;i=i+1){ s=s+foo; if(i===500){ delete foo; foo=20; } } return s })()`,
		`(function(){ var s=0; for(var i=0;i<1000;i=i+1){ s=s+Math.floor(2.7); if(i===700){ Math.floor=function(){return 100}; } } return s })()`,
		`(function(){ var s=0; for(var i=0;i<1000;i=i+1){ if(typeof bar2==="function") s=s+1; if(i===300){ bar2=function(){}; } } return s })()`,
		`(function(){ baz2=1; var s=0; for(var i=0;i<1000;i=i+1){ s=s+baz2; if(i===250){ Object.defineProperty(globalThis,"baz2",{value:5,configurable:true}); } } return s })()`,
	}
	for si, src := range srcs {
		ast, err := parser.Parse("g.js", src)
		if err != nil {
			t.Fatal(err)
		}
		art, err := compiler.Compile(ast)
		if err != nil {
			t.Fatal(err)
		}
		bc := New(mem.New(1<<27, 1<<19))
		bc.LoadProgram(art)
		bc.InstallBuiltins()
		nv := New(mem.New(1<<27, 1<<19), WithNative())
		nv.LoadProgram(art)
		nv.InstallBuiltins()
		for r := 0; r < 6; r++ {
			w, e1 := bc.Run()
			if e1 != nil {
				t.Fatalf("bc %d run %d: %v", si, r, e1)
			}
			g, e2 := nv.Run()
			if e2 != nil {
				t.Fatalf("nat %d run %d: %v", si, r, e2)
			}
			if g != w {
				t.Errorf("shape %d run %d: native %v != bytecode %v", si, r, g, w)
			}
		}
	}
}
