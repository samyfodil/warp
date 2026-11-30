package runtime

import "testing"

// TestIncDecDynamicOperand covers OpToNumeric / OpInc on an operand whose runtime kind is not
// statically known (`o.x++`, `a[j]--`, `++obj.p`). The lowered form guards kind == Number for an
// inline FAdd/FSub and takes SvcToNumeric/SvcInc/SvcDec on a miss; the rows must reach the miss arm:
// BigInt (increments as a BigInt, so it cannot be spelled as SvcNumSub against 1), strings,
// booleans, null, undefined, valueOf objects, and the Symbol that must still throw.
// The inline arm is native/emulator-only, so a divergence from bytecode is the signal.
func TestIncDecDynamicOperand(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		// the fast arm, and the postfix/prefix result values through a dynamic read.
		{"number postfix", `(function(){ var o={x:5}; var r=o.x++; return r+"/"+o.x })()`, "5/6"},
		{"number prefix", `(function(){ var o={x:5}; var r=++o.x; return r+"/"+o.x })()`, "6/6"},
		{"number dec", `(function(){ var o={x:5}; var r=o.x--; return r+"/"+o.x })()`, "5/4"},
		{"index postfix", `(function(){ var a=[7,8]; var j=1; var r=a[j]++; return r+"/"+a[1] })()`, "8/9"},
		{"hot loop", `(function(){ var o={x:0}; for(var i=0;i<50;i++){ o.x++ } return o.x })()`, "50"},
		// the SERVICE arm — a BigInt must increment as a BigInt, not via ToNumber.
		{"bigint postfix", `(function(){ var o={x:5n}; var r=o.x++; return typeof o.x+":"+o.x+"/"+r })()`, "bigint:6/5"},
		{"bigint prefix", `(function(){ var o={x:0n}; var r=++o.x; return typeof r+":"+r })()`, "bigint:1"},
		{"bigint dec", `(function(){ var o={x:1n}; o.x--; return typeof o.x+":"+o.x })()`, "bigint:0"},
		{"bigint large", `(function(){ var o={x:9007199254740993n}; o.x++; return o.x+"" })()`, "9007199254740994"},
		// other non-Number kinds all coerce through ToNumeric.
		{"string numeric", `(function(){ var o={x:"41"}; o.x++; return typeof o.x+":"+o.x })()`, "number:42"},
		{"string empty", `(function(){ var o={x:""}; o.x++; return o.x+"" })()`, "1"},
		{"string junk", `(function(){ var o={x:"zz"}; o.x++; return o.x+"" })()`, "NaN"},
		{"boolean", `(function(){ var o={x:true}; o.x++; return typeof o.x+":"+o.x })()`, "number:2"},
		{"null", `(function(){ var o={x:null}; o.x++; return o.x+"" })()`, "1"},
		{"undefined", `(function(){ var o={x:undefined}; o.x++; return o.x+"" })()`, "NaN"},
		{"missing prop", `(function(){ var o={}; o.x++; return o.x+"" })()`, "NaN"},
		// an object operand runs ToPrimitive — user code, exactly once, before the ±1.
		{"valueOf hook", `(function(){ var n=0; var o={x:{valueOf:function(){n++;return 10}}};
			o.x++; return o.x+"/"+n })()`, "11/1"},
		// postfix yields the COERCED old value, not the original object/string.
		{"postfix coerces result", `(function(){ var o={x:"7"}; var r=o.x++; return typeof r+":"+r })()`, "number:7"},
		// a Symbol has no ToNumeric and must still throw.
		{"symbol throws", `(function(){ var o={x:Symbol("s")}; try{ o.x++ }catch(e){ return e instanceof TypeError?"te":"other" } return "none" })()`, "te"},
		// the update must write back through a SETTER, and read through a GETTER, once each.
		{"accessor round trip", `(function(){ var log=[]; var v=3;
			var o={get x(){log.push("g");return v}, set x(n){log.push("s");v=n}};
			o.x++; return v+"/"+log.join("") })()`, "4/gs"},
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
