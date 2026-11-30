package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestRegExpSymbolDispatch: String.prototype.replace, split and match call a pristine regexp's
// intrinsic @@replace, @@split and @@match directly, without the GetMethod and the call: the pristine
// check for exactly that probe must answer yes, and the results must be the protocol's. The split
// separator is a variable: a literal one is OpRegExpLitSplit's (regexp_lit.go).
func TestRegExpSymbolDispatch(t *testing.T) {
	src := `(function(){ var comma = /,/; return ["a,b,c".replace(/,/g, "-"), JSON.stringify("a,b".split(comma)), JSON.stringify("x1y2".match(/\d/g)), "q".replace(/q/, "$&$&")].join("|"); })()`
	p := compileProgram(t, src)
	hits := map[uint32]int{}
	ZZRegExpFastHook = func(need uint32, ok bool) {
		if ok {
			hits[need]++
		}
	}
	defer func() { ZZRegExpFastHook = nil }()
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if s, want := v.ToString(got), `a-b-c|["a","b"]|["1","2"]|qq`; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	for _, need := range []uint32{1 << reGuardReplace, 1 << reGuardSplit, 1 << reGuardMatch} {
		if hits[need] == 0 {
			t.Errorf("no direct dispatch for probe mask %#x (hits %v)", need, hits)
		}
	}
}
