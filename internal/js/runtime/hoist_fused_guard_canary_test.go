//go:build amd64 || arm64

package runtime

// Soundness canaries for the FUSED shape-word guards the LICM clone omits (hoist.go's
// omittableKindGuard): `bxor(shapeWord, nameKey)` (name mismatch) and
// `band(shapeWord>>32, PropAccessor|PropDeleted)` (accessor or tombstone). Omitting them is sound
// only because any mutation able to flip either verdict runs as a service/call, an EXCLUDED block:
// the iteration is dirty, vF=0, and the clone is re-entered only after a clean ORIGINAL iteration
// re-ran both guards. Each case mutates the read property mid-loop that way (accessor redefinition,
// delete, delete+re-add moving the slot, a shape change moving the name) and asserts bytecode ==
// native == the spec answer at both PGO settings. N is above the hot/OSR thresholds on purpose.

import (
	"fmt"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

func TestHoistFusedGuardCanaries(t *testing.T) {
	const N = 3000
	mid := N / 2
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Baseline: nothing mutates, the clone runs with both guards omitted for every iteration.
		{"stable-own-read", fmt.Sprintf(`(function(){ var o={x:4}; var s=0;
			for(var i=0;i<%d;i=i+1){ s=s+o.x; } return s })()`, N), float64(N * 4)},

		// BAND guard, PropAccessor arm: the slot keeps its name and its position, only the flags
		// change. The name-compare (bxor) still passes, so the accessor/tombstone mask is the ONLY
		// guard standing between the clone and a stale inline value.
		{"becomes-accessor", fmt.Sprintf(`(function(){ var o={x:1}; var s=0;
			for(var i=0;i<%d;i=i+1){ if(i==%d){ Object.defineProperty(o,'x',{get:function(){return 7},configurable:true}); } s=s+o.x; } return s })()`, N, mid),
			float64(mid*1 + (N-mid)*7)},

		// BAND guard, PropDeleted arm: delete leaves a tombstone whose name still compares equal, so
		// again only the flags mask can see it. The post-delete reads must resolve to undefined; the
		// two halves are packed into one number so a frozen guard cannot hide in a cancelling sum.
		{"deleted-tombstone", fmt.Sprintf(`(function(){ var o={x:1}; var s=0; var u=0;
			for(var i=0;i<%d;i=i+1){ if(i==%d){ delete o.x; } if(o.x===undefined){ u=u+1; } else { s=s+o.x; } } return s*1000000+u })()`, N, mid),
			float64(mid*1*1000000 + (N - mid))},

		// Accessor whose getter is itself effectful: every post-mutation iteration must actually CALL
		// it (a frozen guard would return the cached 1 forever and never advance the counter).
		{"accessor-counts-calls", fmt.Sprintf(`(function(){ var n=0; var o={x:1}; var s=0;
			for(var i=0;i<%d;i=i+1){ if(i==%d){ Object.defineProperty(o,'x',{get:function(){ n=n+1; return 2 },configurable:true}); } s=s+o.x; } return s*100000+n })()`, N, mid),
			float64((mid*1+(N-mid)*2)*100000 + (N - mid))},

		// Slot MOVE: delete + re-add lands x past a new property, so the cached entry's name half no
		// longer matches — the bxor arm of the same recogniser.
		{"slot-moved", fmt.Sprintf(`(function(){ var o={x:1,y:2}; var s=0;
			for(var i=0;i<%d;i=i+1){ if(i==%d){ delete o.x; o.z=0; o.x=9; } s=s+o.x; } return s })()`, N, mid),
			float64(mid*1 + (N-mid)*9)},

		// Accessor on the PROTOTYPE, shadowing nothing: the receiver's own miss path re-resolves, and
		// the proto slot's flags are the guarded ones.
		{"proto-becomes-accessor", fmt.Sprintf(`(function(){ var p={x:3}; var o=Object.create(p); var s=0;
			for(var i=0;i<%d;i=i+1){ if(i==%d){ Object.defineProperty(p,'x',{get:function(){return 11},configurable:true}); } s=s+o.x; } return s })()`, N, mid),
			float64(mid*3 + (N-mid)*11)},

		// Back and forth: accessor → data → accessor, so the clone is entered, deopted and re-entered
		// several times with different flag verdicts.
		{"accessor-flapping", fmt.Sprintf(`(function(){ var o={x:1}; var s=0;
			for(var i=0;i<%d;i=i+1){
				if(i==%d){ Object.defineProperty(o,'x',{get:function(){return 5},configurable:true}); }
				if(i==%d){ Object.defineProperty(o,'x',{value:2,writable:true,configurable:true}); }
				if(i==%d){ Object.defineProperty(o,'x',{get:function(){return 8},configurable:true}); }
				s=s+o.x; } return s })()`, N, N/4, N/2, 3*N/4),
			float64(N/4*1 + N/4*5 + N/4*2 + N/4*8)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ast, err := parser.Parse("fusedguard.js", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			art, err := compiler.Compile(ast)
			if err != nil {
				t.Fatal(err)
			}
			runTier := func(opts ...Option) float64 {
				m := mem.New(1<<30, 1<<22)
				v := New(m, opts...)
				if err := v.LoadProgram(art); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				ret, err := v.Run()
				if err != nil {
					t.Fatal(err)
				}
				if !ret.IsNumber() {
					t.Fatalf("%s: non-number %v", tc.name, ret)
				}
				return ret.Number()
			}
			bc := runTier()
			nat := runTier(WithNative())
			if bc != tc.want {
				t.Fatalf("%s: bytecode=%v want %v", tc.name, bc, tc.want)
			}
			if nat != tc.want {
				t.Fatalf("%s: native=%v want %v (bytecode agreed)", tc.name, nat, tc.want)
			}
		})
	}
}
