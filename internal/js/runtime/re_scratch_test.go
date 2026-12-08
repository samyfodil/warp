package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A subject seen for the first time by test, replace (or the native driver's quick exec) decodes into
// vm.reScr; the rows cover a fresh string per call, a user exec that re-enters test while the outer
// call holds the scratch, alternating subjects, surrogate pairs in both unicode modes, and replacers
// that run regex operations of their own. Every `want` is what node v26 prints (v26.8.1; the replace
// rows v26.13.1).
func TestRegExpScratchSubject(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"fresh", `(function(){ var re=/^[a-z]+\d+$/; var n=0; for(var i=0;i<300;i++){ if(re.test("abc"+i)) n++; if(re.test("x"+i+"!")) n+=1000; } return n; })()`, "300"},
		{"reentrant", `(function(){ var re=/b(\d)/; var inner=/^q\d+$/; var log=[]; re.exec=function(s){ log.push(inner.test("q"+s.length)+":"+inner.test("zz")); return RegExp.prototype.exec.call(this,s); }; var r=[]; for(var i=0;i<5;i++){ r.push(re.test("ab"+i)); } return r.join()+"|"+log.join(); })()`,
			"true,true,true,true,true|true:false,true:false,true:false,true:false,true:false"},
		{"alternating", `(function(){ var re=/(\d)/g, out=[]; var a="a1b2", b="c3d4"; for(var i=0;i<4;i++){ out.push((i%2?a:b).replace(re,"<$1>"), /\d/.test(i%2?a:b+i), (/x(.)/u).exec("x😀"+i)[1].length); } return out.join(); })()`,
			"c<3>d<4>,true,2,a<1>b<2>,true,2,c<3>d<4>,true,2,a<1>b<2>,true,2"},
		{"surrogates", `(function(){ var n=0; for(var i=0;i<200;i++){ var s="😀"+i; if(/^.\d+$/u.test(s)) n++; if(/^..\d+$/.test(s)) n+=1000; var m=/(\d+)/.exec(s); n+=m.index; } return n; })()`, "200600"},
		// replace holds the scratch while its replacer runs, and the replacer tests and replaces
		// fresh subjects of its own.
		{"replace", `(function(){ var re=/(\d)/g, inner=/^éq\d+$/, out=[]; for(var i=0;i<4;i++){ var s="éa"+i+"b"+(i+1); out.push(s.replace(re, function(m,d){ return "<"+d+inner.test("éq"+d)+("éz"+d).replace(/z(\d)/, "[$1]")+">"; }), s.replace(re, "$1$1")); } return out.join(); })()`,
			"éa<0trueé[0]>b<1trueé[1]>,éa00b11,éa<1trueé[1]>b<2trueé[2]>,éa11b22,éa<2trueé[2]>b<3trueé[3]>,éa22b33,éa<3trueé[3]>b<4trueé[4]>,éa33b44"},
		// The replacer works on the subject replace holds: test shares the scratch, match takes a copy.
		{"replace-same", `(function(){ var out=[]; for(var i=0;i<3;i++){ var s="éx"+i+"y"+i; out.push(s.replace(/(\d)/g, function(m,d){ return "["+s.replace(/x/, "X")+"|"+/y\d$/.test(s)+"|"+s.match(/é(.)/)[1]+"]"; })); } return out.join(); })()`,
			"éx[éX0y0|true|x]y[éX0y0|true|x],éx[éX1y1|true|x]y[éX1y1|true|x],éx[éX2y2|true|x]y[éX2y2|true|x]"},
	})
}

// A fresh subject of replace decodes into the scratch, which the replacer's run leaves alone and the
// call hands back.
//
// Ablate: hostRegExpReplace takes its subject with newSubject (no scratch); the scratch stays empty.
func TestRegExpScratchReplaceFires(t *testing.T) {
	p := compileProgram(t, `(function(){ var re=/(\d)/g, n=0; for(var i=0;i<50;i++){ n+=("é"+i).replace(re, function(m,d){ return d+d; }).length; } return n; })()`)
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
	if s := v.ToString(got); s != "230" {
		t.Fatalf("got %s, want 230", s)
	}
	if v.reScr.busy != 0 {
		t.Fatalf("reScr.busy = %d after the run, want 0", v.reScr.busy)
	}
	if u := string(utf16Units(v.reScr.dec.units)); u != "\xe949" {
		t.Fatalf("scratch holds %q, want the last subject é49", u)
	}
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
