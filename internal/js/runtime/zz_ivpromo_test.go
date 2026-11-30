//go:build amd64

package runtime

// The clone-private induction variable (hoist.go ivPromo) renames the loop counter inside the
// dense-read clone body and copies it back on every clone-LEAVING edge. If any leaving edge is
// missed, the counter the ORIGINAL body (or a service) then observes is stale — a wrong answer,
// not a crash. These run each shape on BOTH tiers and compare: the loop must be left with the
// counter the source semantics demand, through a break, a mid-loop service, and a normal exit.

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

func zzIVRun(t *testing.T, src string, native bool) string {
	t.Helper()
	ast, err := parser.Parse("iv.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	var opts []Option
	if native {
		opts = append(opts, WithNative())
	}
	v := New(mem.New(1<<26, 1<<20), opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	var last string
	for i := 0; i < 3; i++ { // warm: let the clone become resident, then read the steady state
		r, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		last = v.ToString(r)
	}
	if native && !v.lastRanNative {
		t.Fatal("native leg did not run natively — the clone under test was never exercised")
	}
	return last
}

func TestZZIVPromoWriteBack(t *testing.T) {
	big := zzBigArr(64)
	// Expected values are computed independently, not read back from either tier: two tiers can
	// agree and both be wrong.
	for _, c := range []struct{ name, src, want string }{
		// The counter must survive a BREAK out of the middle of the clone.
		{"break mid-loop", `(function(){var a=` + big + `;var i;var s=0;for(i=0;i<a.length;i=i+1){if(i===37)break;s=s+a[i];}return ""+i+","+s;})()`, "37,122"},
		// …a normal exit: i must be a.length afterwards.
		{"normal exit", `(function(){var a=` + big + `;var i;var s=0;for(i=0;i<a.length;i=i+1){s=s+a[i];}return ""+i+","+s;})()`, "64,224"},
		// …a service inside the loop (an excluded block ⇒ the vF=0 stub path).
		{"service in loop", `(function(){var a=` + big + `;var i;var s="";for(i=0;i<a.length;i=i+1){s=s+String(a[i]);}return ""+i+","+s.length;})()`, "64,64"},
		// …a nested re-entered loop, which is the shape the clone is actually tuned for.
		{"re-entered", `(function(){var a=` + big + `;var i;var s=0;for(var k=0;k<9;k=k+1){for(i=0;i<a.length;i=i+1){s=s+a[i];}}return ""+i+","+s;})()`, "64,2016"},
		// …an early return from inside the loop body.
		{"return inside", `(function(){var a=` + big + `;for(var i=0;i<a.length;i=i+1){if(a[i]===11)return "hit@"+i;}return "none@"+i;})()`, "none@64"},
		// …a counter that does not start at zero.
		{"seeded counter", `(function(){var a=` + big + `;var i;var s=0;for(i=5;i<a.length;i=i+1){s=s+a[i];}return ""+i+","+s;})()`, "64,214"},
	} {
		bc := zzIVRun(t, c.src, false)
		nat := zzIVRun(t, c.src, true)
		if bc != nat {
			t.Errorf("%s: TIER DISAGREEMENT bytecode=%q native=%q", c.name, bc, nat)
			continue
		}
		if nat != c.want {
			t.Errorf("%s: got %q want %q (both tiers agree, so this is a real wrong answer)", c.name, nat, c.want)
			continue
		}
		t.Logf("%-16s %s", c.name, nat)
	}
}
