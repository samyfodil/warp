package runtime

import "testing"

// TestNullishDynamicOperand covers `??` on a DYNAMIC (rtVal) operand — the form real code writes,
// `o.x ?? fallback`, where the left side is a property read and so has no static type.
//
// The cases that matter are the falsy-but-NOT-nullish values: 0, "", false and NaN must all be
// KEPT, which is the entire difference between `??` and `||`. Nullish is exactly {undefined, null},
// a property of the kind word alone, so the lowered form is two kind compares and no payload read.
func TestNullishDynamicOperand(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"undefined is nullish", `(function(){var o={x:undefined};return String(o.x ?? "D")})()`, "D"},
		{"null is nullish", `(function(){var o={x:null};return String(o.x ?? "D")})()`, "D"},
		{"missing prop is nullish", `(function(){var o={};return String(o.x ?? "D")})()`, "D"},
		// falsy but NOT nullish — the whole point of the operator.
		{"zero is kept", `(function(){var o={x:0};return String(o.x ?? "D")})()`, "0"},
		{"empty string is kept", `(function(){var o={x:""};return String(o.x ?? "D")})()`, ""},
		{"false is kept", `(function(){var o={x:false};return String(o.x ?? "D")})()`, "false"},
		{"NaN is kept", `(function(){var o={x:NaN};return String(o.x ?? "D")})()`, "NaN"},
		{"negative zero is kept", `(function(){var o={x:-0};return String(o.x ?? "D")})()`, "0"},
		{"object is kept", `(function(){var o={x:{}};return String(typeof (o.x ?? "D"))})()`, "object"},
		{"function is kept", `(function(){var o={x:function(){}};return String(typeof (o.x ?? "D"))})()`, "function"},
		// `||` on the same operand takes the other branch — pins that we did not conflate them.
		{"CONTROL || on zero", `(function(){var o={x:0};return String(o.x || "D")})()`, "D"},
		// chaining and the compound form.
		{"chained falls through", `(function(){var o={};return String(o.a ?? o.b ?? 3)})()`, "3"},
		{"chained stops at zero", `(function(){var o={a:null,b:0};return String(o.a ?? o.b ?? 3)})()`, "0"},
		{"??= keeps zero", `(function(){var o={x:0};o.x ??= 9;return String(o.x)})()`, "0"},
		{"??= fills missing", `(function(){var o={};o.x ??= 9;return String(o.x)})()`, "9"},
		// in a loop, so it runs on the lowered/hot path rather than once.
		{"in a hot loop", `(function(){var a=[1,null,0,undefined,2];var s="";
			for(var k=0;k<50;k=k+1){ s=""; for(var i=0;i<a.length;i=i+1){ s=s+(a[i] ?? "N")+","; } } return s})()`,
			"1,N,0,N,2,"},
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
