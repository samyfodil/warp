package runtime

import "testing"

// TestBooleanDefaultMerge covers a static boolean joining a dynamic value at a control-flow merge, the shape `function f(enabled = false)` produces (`arg === undefined ? <default> : arg`). The join must stay rtVal rather than degrade to rtUnknown and drop the function to the bytecode tier.
//
// The risk these target: a boolean's register holds f64 0.0/1.0 but a value.Bool's payload is the
// integer 0/1, so canonicalizing on the edge rewrites the payload in place. If that conversion is
// wrong or misplaced the value stops being a boolean — so every case checks `typeof` and identity
// against true/false, never mere truthiness, which would pass either way.
func TestBooleanDefaultMerge(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"typeof survives", `(function(){function f(e=false){return typeof e+":"+e} return f()+"|"+f(true)+"|"+f(0)})()`,
			"boolean:false|boolean:true|number:0"},
		{"strict identity", `(function(){function f(s=true){return s===true}return String(f())+","+String(f(false))})()`,
			"true,false"},
		{"destructured default", `(function(){function f({cache=true}={}){return typeof cache+":"+cache}return f()+"|"+f({cache:0})})()`,
			"boolean:true|number:0"},
		{"explicit ternary form", `(function(){function f(a){var b=a===undefined?false:a;return typeof b+":"+b}return f()+"|"+f("x")})()`,
			"boolean:false|string:x"},
		{"used as a condition", `(function(){function f(e=false){return e?1:2}return String(f())+","+String(f(true))})()`,
			"2,1"},
		{"String() and negation", `(function(){function f(e=false){return String(e)+String(!e)}return f()+"|"+f(true)})()`,
			"falsetrue|truefalse"},
		{"loose equality", `(function(){function f(e=false){return e==false}return String(f())})()`, "true"},
		{"in a loop", `(function(){function f(v=true){var s="";for(var i=0;i<3;i=i+1){s=s+(v?"T":"F")}return s}return f()+f(false)})()`,
			"TTTFFF"},
		// The ternary join at expression level: a number arm against a boolean arm.
		{"number vs boolean join", `(function(){var r=(1<2)?3:(4<5);return typeof r+":"+r})()`, "number:3"},
		{"boolean vs number join", `(function(){var r=(1>2)?3:(4<5);return typeof r+":"+r})()`, "boolean:true"},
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
