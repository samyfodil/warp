package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A subject seen for the first time by test (or the native driver's quick exec) decodes into
// vm.reScr; the rows cover a fresh string per call, a user exec that re-enters test while the outer
// call holds the scratch, alternating subjects, and surrogate pairs in both unicode modes. Every
// `want` is what node v26.8.1 prints.
func TestRegExpScratchSubject(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"fresh", `(function(){ var re=/^[a-z]+\d+$/; var n=0; for(var i=0;i<300;i++){ if(re.test("abc"+i)) n++; if(re.test("x"+i+"!")) n+=1000; } return n; })()`, "300"},
		{"reentrant", `(function(){ var re=/b(\d)/; var inner=/^q\d+$/; var log=[]; re.exec=function(s){ log.push(inner.test("q"+s.length)+":"+inner.test("zz")); return RegExp.prototype.exec.call(this,s); }; var r=[]; for(var i=0;i<5;i++){ r.push(re.test("ab"+i)); } return r.join()+"|"+log.join(); })()`,
			"true,true,true,true,true|true:false,true:false,true:false,true:false,true:false"},
		{"alternating", `(function(){ var re=/(\d)/g, out=[]; var a="a1b2", b="c3d4"; for(var i=0;i<4;i++){ out.push((i%2?a:b).replace(re,"<$1>"), /\d/.test(i%2?a:b+i), (/x(.)/u).exec("x😀"+i)[1].length); } return out.join(); })()`,
			"c<3>d<4>,true,2,a<1>b<2>,true,2,c<3>d<4>,true,2,a<1>b<2>,true,2"},
		{"surrogates", `(function(){ var n=0; for(var i=0;i<200;i++){ var s="😀"+i; if(/^.\d+$/u.test(s)) n++; if(/^..\d+$/.test(s)) n+=1000; var m=/(\d+)/.exec(s); n+=m.index; } return n; })()`, "200600"},
	})
}

// The scratch is actually what a fresh-string test decodes into, and every holder hands it back. The
// subject is not all ASCII: an all-ASCII one is matched in the arena (reASCIIInput), with no decode.
func TestRegExpScratchFires(t *testing.T) {
	p := compileProgram(t, `(function(){ var re=/^\u00e9\d+$/, n=0; for(var i=0;i<50;i++){ if(re.test("\u00e9"+i)) n++; } return n; })()`)
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.ToString(got); s != "50" {
		t.Fatalf("got %s, want 50", s)
	}
	if v.reScr.busy != 0 {
		t.Fatalf("reScr.busy = %d after the run, want 0", v.reScr.busy)
	}
	if u := string(utf16Units(v.reScr.dec.units)); u != "\xe949" {
		t.Fatalf("scratch holds %q, want the last subject \u00e949", u)
	}
}

func utf16Units(u []uint16) []byte {
	b := make([]byte, len(u))
	for i, c := range u {
		b[i] = byte(c)
	}
	return b
}
