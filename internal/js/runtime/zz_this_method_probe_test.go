//go:build amd64 || arm64

package runtime

// Correctness for the this_method shape: `class C{m(){return this.x}}; var o=new C(); o.x=1; for(...) s+=o.m()`.
// The loop body chains two property reads whose lowering reuses one scratch register across the two
// sequential reads; splitReusedScratch disambiguates them so hoist.go tryHoistLoop can hoist.

import (
	"fmt"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

func thisMethodSrc(n int) string {
	return fmt.Sprintf(`(function(){
		class C { m() { return this.x; } }
		var o = new C();
		o.x = 1;
		var s = 0;
		for (var i = 0; i < %d; i = i + 1) { s = s + o.m(); }
		return s;
	})()`, n)
}

// thisMethodN is 3000, comfortably into the hoisted+split regime: the canaries below must exercise
// the hoisted-and-split path, not just the cold one.
const thisMethodN = 3000

// TestThisMethodCorrectness: bytecode oracle vs lowered native over the base shape plus the canaries
// (alternating receivers, own-prop-shadow, mid-loop mutation of the read value).
func TestThisMethodCorrectness(t *testing.T) {
	half := thisMethodN / 2
	mid := thisMethodN / 2 // the "i == mid" mutation point in the mid-loop shapes below
	shapes := map[string]struct {
		src  string
		want float64
	}{
		"base": {thisMethodSrc(thisMethodN), float64(thisMethodN)},
		"alternating-receivers": {fmt.Sprintf(`(function(){
			class C { m() { return this.x; } }
			var o1 = new C(); o1.x = 1;
			var o2 = new C(); o2.x = 100;
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) {
				var o = (i & 1) ? o2 : o1;
				s = s + o.m();
			}
			return s;
		})()`, thisMethodN), float64(half*1 + half*100)},
		"own-prop-shadow-mid-loop": {fmt.Sprintf(`(function(){
			class C { m() { return this.x; } }
			var o = new C(); o.x = 1;
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) {
				if (i == %d) { o.m = function(){ return 999; }; }
				s = s + o.m();
			}
			return s;
		})()`, thisMethodN, mid), float64(mid*1 + (thisMethodN-mid)*999)},
		"x-mutated-mid-loop": {fmt.Sprintf(`(function(){
			class C { m() { return this.x; } }
			var o = new C(); o.x = 1;
			var s = 0;
			for (var i = 0; i < %d; i = i + 1) {
				if (i == %d) { o.x = 42; }
				s = s + o.m();
			}
			return s;
		})()`, thisMethodN, mid), float64(mid*1 + (thisMethodN-mid)*42)},
	}
	for name, sh := range shapes {
		t.Run(name, func(t *testing.T) {
			bcAst, err := parser.Parse("probe.js", sh.src)
			if err != nil {
				t.Fatal(err)
			}
			art, err := compiler.Compile(bcAst)
			if err != nil {
				t.Fatal(err)
			}
			m := mem.New(1<<30, 1<<22)
			vBc := New(m)
			if err := vBc.LoadProgram(art); err != nil {
				t.Fatal(err)
			}
			if err := vBc.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			bcRet, err := vBc.Run()
			if err != nil {
				t.Fatal(err)
			}

			m2 := mem.New(1<<30, 1<<22)
			vN := New(m2, WithNative())
			if err := vN.LoadProgram(art); err != nil {
				t.Fatal(err)
			}
			if err := vN.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			nRet, err := vN.Run()
			if err != nil {
				t.Fatal(err)
			}

			if !bcRet.IsNumber() || bcRet.Number() != sh.want {
				t.Fatalf("%s: bytecode got %v want %v", name, bcRet, sh.want)
			}
			if !nRet.IsNumber() || nRet.Number() != sh.want {
				t.Fatalf("%s: native got %v want %v", name, nRet, sh.want)
			}
		})
	}
}
