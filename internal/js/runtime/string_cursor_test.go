package runtime

import (
	"fmt"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
)

// A string not all ASCII read by index, in order, backwards, at random, past either end, across
// surrogate pairs and lone surrogates, through charCodeAt, codePointAt, charAt, at, s[i], a String
// object and one that grows: the string cursor reads what node reads.
func TestStringCursorReads(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"cursor", `(function(){
  var seed=7, u=[], pool=[0x41,0x7a,0xe9,0xff,0x100,0x3c0,0x4e2d,0xffff,0xd83d,0xd800,0xdc00,0xde00];
  function r(n){ seed=(seed*1103515245+12345)&0x7fffffff; return seed%n; }
  for (var i=0;i<4000;i++){ var k=r(pool.length); if(pool[k]===0xd83d) u.push(0xd83d,0xde00); else u.push(pool[k]); }
  var s=String.fromCharCode.apply(null,u), h=0, n=s.length;
  for (var i=0;i<n;i++) h=(h*31+s.charCodeAt(i))|0;
  for (var i=n-1;i>=0;i--) h=(h*31+s.charCodeAt(i))|0;
  for (var j=0;j<3000;j++){ var c=s.charCodeAt(r(n+3)-1); h=(h*31+(c!==c?-7:c))|0; }
  for (var i=0;i<n;i+=3) h=(h*31+s.codePointAt(i))|0;
  for (var i=0;i<n;i+=5) { if (s[i]!==s.charAt(i) || s.at(i-n)!==s[i]) return "mismatch "+i; h=(h*31+s[i].charCodeAt(0))|0; }
  var o=new String(s); h=(h*31+o.length+o[n-1].charCodeAt(0))|0;
  var g="é"; for (var i=0;i<50;i++){ g+="ü"+i; h=(h*31+g.length+g.charCodeAt(g.length-2))|0; }
  return n+" "+h;
})()`, "5312 -1993700016"}})
}

// A loop over the length and code units of a string not all ASCII, as a page decoding atob's output
// does, reads each unit once rather than walking the string from its start at each: four times the
// units cost about four times the time on either tier, where a walk from the start costs sixteen.
func TestStringCursorLoopIsLinear(t *testing.T) {
	src := func(n int) string {
		return fmt.Sprintf(`(function(){ var a=[]; for (var i=0;i<%d;i++) a.push(String.fromCharCode(i&255)); var s=a.join(""), t=0; for (var i=0;i<s.length;i++) t=(t+s.charCodeAt(i)+s[i].length)|0; return t; })()`, n)
	}
	runTierStringCases(t, []tierStringCase{{"loop", src(1 << 18), "33685504"}})
	for _, opts := range [][]Option{nil, {WithNative()}} {
		cost := func(n int) time.Duration {
			p := compileProgram(t, src(n))
			best := time.Duration(1<<63 - 1)
			for range 3 {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				start := hostos.Monotonic()
				if _, err := v.Run(); err != nil {
					t.Fatal(err)
				}
				best = min(best, time.Duration(hostos.Monotonic()-start))
			}
			return best
		}
		// A busy machine can slow one measurement past the bar; a walk from the start misses it on
		// every one.
		var small, large time.Duration
		for range 3 {
			if small, large = cost(1<<14), cost(1<<16); large <= 8*small {
				break
			}
		}
		if large > 8*small {
			t.Errorf("native %v: %d units took %v, %d took %v", len(opts) > 0, 1<<14, small, 1<<16, large)
		}
	}
}
