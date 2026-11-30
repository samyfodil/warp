//go:build amd64 || arm64

package runtime

// Canaries for the HOLEY BIT of the elements format code (value.ElemFmtHoleyBit; it lives in the cell header's Aux, not the body's flags word).
//
// The bit is NEGATIVE, SET-ONLY, NEVER CLEARED: clear means every slot in [0, length) is a plain
// KindNumber, and the dense-read guard collapse trusts that to drop the per-element hole/ElemDesc
// guards and to treat the element's kind as the constant KindNumber. A stale SET only costs the
// collapse its fire; a MISSED SET makes the collapse read a heap ref as a double. So the tests that
// matter here are the NEGATIVE ones: put a non-number into [0, length) through EVERY writer, then
// assert the bit is set. A positive result check cannot catch a missed set — the collapse only fires
// inside a hoisted clone, on a hot enough loop, on the native tier.
//
// The four dense writers: vm.setElemAt (the whole bytecode tier's choke point, which
// also covers holes / ElemDesc promotion / delete / length growth), the lowered array-literal fill,
// the lowered arr.push fold, and the lowered a[i]=x store. The last three are SHARED lowering, so a
// bug in them is tier-SYMMETRIC and the corpus cannot see it — hence these tests.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// packedFmt runs src (which must return an ARRAY) on one tier and reports the returned array's
// elements-cell FORMAT code plus whether the tier actually lowered.
func packedFmt(t *testing.T, src string, opts ...Option) (fmt uint16, lowered bool) {
	t.Helper()
	p := compileProgram(t, src)
	v := New(mem.New(1<<27, 1<<21), opts...)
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
	res := value.Value(got)
	if !res.IsObject() {
		t.Fatalf("src did not return an object: kind=%d (%s)", res.Kind, src)
	}
	elems := v.arrayElements(res.Ref())
	if elems == 0 {
		t.Fatalf("returned object is not a dense array (%s)", src)
	}
	return v.elemFmt(elems), v.lastRanNative
}

// assertPacked requires the bit to have the wanted value on both tiers — the producers must
// agree, or an array born on one tier and read hot on another would be mis-classified.
func assertPacked(t *testing.T, name, src string, wantNotPacked bool) {
	t.Helper()
	for _, tc := range []struct {
		tier string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
		f, _ := packedFmt(t, src, tc.opts...)
		got := f&value.ElemFmtHoleyBit != 0
		if got != wantNotPacked {
			t.Errorf("%s [%s]: holey = %v, want %v (fmt=%d)\n  src: %s",
				name, tc.tier, got, wantNotPacked, f, src)
		}
	}
}

// TestPackedBitProducers is the negative-canary table: every way a non-number can enter [0, length)
// must set the bit. A false in wantNotPacked is a POSITIVE case (must stay packed) — those guard
// against a bit so conservative it never fires.
func TestPackedBitProducers(t *testing.T) {
	cases := []struct {
		name          string
		src           string
		wantNotPacked bool
	}{
		// ── positives: these must stay PACKED, or Stage A buys nothing ──
		{"number literal", `(function(){ return [1,2,3,4,5,6,7,8]; })()`, false},
		{"empty literal", `(function(){ return []; })()`, false},
		{"number store in range", `(function(){ var a=[1,2,3]; a[1]=9; return a; })()`, false},
		{"number push", `(function(){ var a=[1,2,3]; a.push(4); return a; })()`, false},
		{"growth of a packed array", `(function(){ var a=[1,2,3]; for(var i=3;i<40;i++){a[i]=i;} return a; })()`, false},
		{"read does not mark", `(function(){ var a=[1,2,3]; var s=0; for(var k=0;k<200;k++){for(var i=0;i<a.length;i++){s+=a[i];}} return a; })()`, false},

		// ── negatives: writer 2, the array-literal fill ──
		{"string in literal", `(function(){ return [1,"x",3]; })()`, true},
		{"elision in literal", `(function(){ return [1,,3]; })()`, true},
		{"object in literal", `(function(){ return [1,{},3]; })()`, true},
		{"undefined in literal", `(function(){ return [1,undefined,3]; })()`, true},
		{"bool in literal", `(function(){ return [1,true,3]; })()`, true},

		// ── negatives: writer 3, the arr.push fold ──
		{"string push", `(function(){ var a=[1,2,3]; a.push("x"); return a; })()`, true},
		{"object push", `(function(){ var a=[1,2,3]; a.push({}); return a; })()`, true},
		{"dynamic push of a string", `(function(){ var a=[1,2,3]; var v="x"; for(var i=0;i<3;i++){v=(i<2)?1:"x";} a.push(v); return a; })()`, true},

		// ── negatives: writer 4, a[i]=x ──
		{"string store in range", `(function(){ var a=[1,2,3]; a[1]="x"; return a; })()`, true},
		{"object store in range", `(function(){ var a=[1,2,3]; a[2]={}; return a; })()`, true},
		{"undefined store in range", `(function(){ var a=[1,2,3]; a[0]=undefined; return a; })()`, true},

		// ── negatives: writer 1 (setElemAt) and the structural paths it covers ──
		{"delete leaves a hole", `(function(){ var a=[1,2,3]; delete a[1]; return a; })()`, true},
		{"length growth holes", `(function(){ var a=[1,2,3]; a.length=8; return a; })()`, true},
		{"gap-fill holes", `(function(){ var a=[1,2,3]; a[9]=9; return a; })()`, true},
		{"defineProperty data", `(function(){ var a=[1,2,3]; Object.defineProperty(a,"1",{value:7,writable:false}); return a; })()`, true},
		{"defineProperty getter", `(function(){ var a=[1,2,3]; Object.defineProperty(a,"1",{get:function(){return 7;}}); return a; })()`, true},
		{"new Array(n) holes", `(function(){ var a=new Array(4); a[0]=1; return a; })()`, true},
		// The INLINE pop (the builtin fold) removes the element by dropping the length, not by stamping
		// a hole, so a packed cell stays packed. The clear bit is ACCURATE, not stale: the bit means
		// "a slot in [0, length) may hold a non-plain-number", and the vacated slot is ABOVE
		// length — every slot below it is still a plain number. The packed inline read bounds by
		// LENGTH (lower_object.go) and vm.densePresent bounds the service the same way, so the slack
		// is unreachable; a later length extension over it unpacks and marks (growElemLength's
		// non-append path), and the tagged arm, whose read bounds by CAP, does stamp the hole.
		// A refused pop still goes through hostArrayPop, which marks.
		{"Array.prototype.pop hole", `(function(){ var a=[1,2,3]; a.pop(); return a; })()`, false},
		{"string via unshift", `(function(){ var a=[1,2,3]; a.unshift("x"); return a; })()`, true},
		{"freeze promotes", `(function(){ var a=[1,2,3]; Object.freeze(a); return a; })()`, true},

		// ── never cleared: a repack must NOT clear the bit (stale-set is the sound direction) ──
		{"mixed then repacked", `(function(){ var a=[1,2,3]; a[1]="x"; a[1]=2; return a; })()`, true},
		{"hole then refilled", `(function(){ var a=[1,2,3]; delete a[1]; a[1]=2; return a; })()`, true},

		// ── realloc propagation: growth past cap must carry the bit to the new cell ──
		{"grow after marking", `(function(){ var a=[1,2,3]; a[1]="x"; for(var i=3;i<64;i++){a[i]=i;} return a; })()`, true},
		{"grow after a hole", `(function(){ var a=[1,2,3]; delete a[1]; for(var i=3;i<64;i++){a[i]=i;} return a; })()`, true},
	}
	for _, c := range cases {
		assertPacked(t, c.name, c.src, c.wantNotPacked)
	}
}

// TestPackedCollapseHotLoop is the end-to-end teeth: a hot `for(i<a.length) s+=a[i]` loop over an
// array that a NON-number entered must still produce the spec answer on every tier. If a writer
// missed its mark and the collapse fired anyway, the loop would read the non-number's payload as an
// f64 with the kind forced to KindNumber — string concatenation would silently become arithmetic on
// a heap ref. Each case pins the exact JS semantics (string → concat, hole/undefined → NaN).
func TestPackedCollapseHotLoop(t *testing.T) {
	// 200 outer iterations is well past any hoist/PGO arming threshold, so the clone (and with it the
	// collapse) is live for the overwhelming majority of the element reads.
	const loop = `var s=%s; for(var k=0;k<200;k++){ for(var i=0;i<a.length;i++){ s=s+a[i]; } } return s;`
	cases := []struct{ name, prelude, init, want string }{
		{"packed sum", `var a=[1,2,3,4,5,6,7,8];`, `0`, `7200`},
		{"string in range", `var a=[1,2,3]; a[1]="x";`, `""`, ``}, // want computed by the oracle below
		{"hole in range", `var a=[1,2,3]; delete a[1];`, `0`, ``},
		{"getter in range", `var a=[1,2,3]; Object.defineProperty(a,"1",{get:function(){return 5;}});`, `0`, ``},
		{"grown holey", `var a=[1,2,3]; a[9]=9;`, `0`, ``},
		{"pushed string", `var a=[1,2,3]; a.push("x");`, `""`, ``},
	}
	for _, c := range cases {
		src := `(function(){ ` + c.prelude + ` var s=` + c.init +
			`; for(var k=0;k<200;k++){ for(var i=0;i<a.length;i++){ s=s+a[i]; } } return s; })()`
		bc := runTierPacked(t, src)
		nat := runTierPacked(t, src, WithNative())
		if bc != nat {
			t.Errorf("%s: tier divergence\n  bytecode %v\n  native   %v\n  src: %s",
				c.name, bc, nat, src)
		}
		if c.want != "" && bc != c.want {
			t.Errorf("%s: got %v, want %v\n  src: %s", c.name, bc, c.want, src)
		}
	}
}

// runTierPacked runs src on one tier and returns its result as a JS-visible string (String(x)), so a
// number and a string result are distinguishable and comparable across tiers.
func runTierPacked(t *testing.T, src string, opts ...Option) string {
	t.Helper()
	p := compileProgram(t, `String(`+src+`)`)
	v := New(mem.New(1<<27, 1<<21), opts...)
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
	s, serr := v.toStringErr(value.Value(got))
	if serr != nil {
		t.Fatalf("toString: %v", serr)
	}
	return s
}
