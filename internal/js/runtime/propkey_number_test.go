package runtime

import "testing"

// TestNumberPropertyKeyIdentity covers OpToPropertyKey leaving a NUMBER key alone instead of
// building its decimal string. The claim being tested is that ToPropertyKey on a Number is
// unobservable — it runs no user code, and every consumer coerces its own key — so a computed key
// that stays numeric behaves identically. The cases that would catch it are the ones where the key
// VALUE reaches user code or a string-keyed structure: a Proxy trap, for-in, Object.keys,
// defineProperty, delete, `in`, and the {[k]: v} define paths that genuinely need a string ref.
//
// Every case runs on all three tiers and must agree — a number key surviving into a Proxy trap
// where the spec says "0" would show up as a tier divergence here.
func TestNumberPropertyKeyIdentity(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		// the shape the change exists for: compound indexed assign keeps the dense-element path.
		{"compound index assign", `(function(){ var a=[0,0,0]; for(var i=0;i<6;i++){ a[i%3]+=i; } return a.join(",") })()`, "3,5,7"},
		{"compound index sub", `(function(){ var a=[9,9]; var j=1; a[j]-=4; return a.join(",") })()`, "9,5"},
		{"index update postfix", `(function(){ var a=[1,2]; var j=0; a[j]++; return a.join(",") })()`, "2,2"},
		// a computed NUMBER key must still create a STRING-keyed property.
		{"computed literal key", `(function(){ var n=3; var o={[n]:100}; return o[3]+"/"+o["3"] })()`, "100/100"},
		{"computed key is string", `(function(){ var n=3; var o={[n]:1}; return Object.keys(o)[0]+typeof Object.keys(o)[0] })()`, "3string"},
		{"computed accessor key", `(function(){ var n=2; var o={get [n](){return 7}}; return o[2]+"/"+o["2"] })()`, "7/7"},
		// the key value reaching USER CODE: a Proxy trap receives the property key, and the spec
		// says it is always a string (or symbol) — never a number.
		{"proxy get trap key", `(function(){ var p=new Proxy({},{get:function(t,k){return typeof k+":"+k}});
			var n=0; return p[n] })()`, "string:0"},
		{"proxy set trap key", `(function(){ var seen=""; var p=new Proxy({},{set:function(t,k,v){seen=typeof k+":"+k;return true}});
			var n=5; p[n]=1; return seen })()`, "string:5"},
		{"proxy compound assign", `(function(){ var log=[]; var p=new Proxy({7:1},{
			get:function(t,k){log.push("g"+typeof k);return t[k]},
			set:function(t,k,v){log.push("s"+typeof k);t[k]=v;return true}});
			var n=7; p[n]+=1; return log.join(",")+"/"+p[7] })()`, "gstring,sstring/2"},
		// non-integer and edge-case numbers must key the same way a string would.
		{"fractional key", `(function(){ var o={}; var n=1.5; o[n]=8; return o["1.5"]+"/"+Object.keys(o)[0] })()`, "8/1.5"},
		{"negative zero key", `(function(){ var o={}; var n=-0; o[n]=3; return o["0"]+"/"+Object.keys(o)[0] })()`, "3/0"},
		{"exponential key", `(function(){ var o={}; var n=1e21; o[n]=4; return o["1e+21"]+"/"+Object.keys(o)[0] })()`, "4/1e+21"},
		{"nan key", `(function(){ var o={}; var n=0/0; o[n]=5; return o["NaN"]+"/"+Object.keys(o)[0] })()`, "5/NaN"},
		// other consumers of a computed key.
		{"delete computed", `(function(){ var a=[1,2,3]; var j=1; delete a[j]; return a[0]+"/"+a[1]+"/"+a[2] })()`, "1/undefined/3"},
		{"in computed", `(function(){ var o={4:1}; var n=4; return (n in o)+"/"+((5 in o)) })()`, "true/false"},
		{"defineProperty numeric", `(function(){ var o={}; var n=2; Object.defineProperty(o,n,{value:6,enumerable:true});
			return o[2]+"/"+Object.keys(o)[0] })()`, "6/2"},
		{"for-in over numeric keys", `(function(){ var o={}; var n=1; o[n]=1; o[2]=2; var s="";
			for(var k in o){ s+=typeof k+k } return s })()`, "string1string2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, tc.src)
			if bc != nat {
				t.Fatalf("tier divergence: bytecode=%q native=%q", bc, nat)
			}
			if bc != tc.want {
				t.Fatalf("got %q, want %q", bc, tc.want)
			}
		})
	}
}
