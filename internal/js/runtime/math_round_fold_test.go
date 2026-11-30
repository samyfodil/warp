package runtime

import "testing"

// TestMathRoundFold: `Math.round(x)` folds like the other unary Math methods. JS rounds half UP
// (2.5 -> 3, -2.5 -> -2), which no roundsd mode does; the fold computes `r = ceil(x); r - (r-0.5 > x)`,
// which is half-up by construction and exact where the textbook floor(x+0.5) is not:
// 0.49999999999999994 rounds to 0, not 1 (M2).
//
// Covered: half-way both signs (M1), the precision cases and the 2^52 boundary (M2), every signed
// zero the sequence must preserve (M3 -- -0.2 and -0.5 give -0), NaN/+-Infinity/MAX_VALUE (M4),
// warm loops of 1000/600/800/500 iterations so the LOWERED tier answers rather than the bytecode one
// (M5, M6, M10, M14), a patch mid-loop (M7), the refusals that must reach the real method and coerce
// (M8, M9 -- valueOf runs exactly once, M12 -- BigInt TypeError), a detached reference (M11), and
// denormals (M13). Every value is node's.
func TestMathRoundFold(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"M1", `(function(){ return [Math.round(2.5),Math.round(-2.5),Math.round(2.4),Math.round(-2.6),Math.round(0.5),Math.round(-0.5)].join(",") })()`, "3,-2,2,-3,1,0"},
		{"M2", `(function(){ return Math.round(0.49999999999999994)+","+Math.round(4503599627370495.5)+","+Math.round(-4503599627370495.5) })()`, "0,4503599627370496,-4503599627370495"},
		{"M3", `(function(){ return (1/Math.round(-0.2))+","+(1/Math.round(-0))+","+(1/Math.round(0))+","+(1/Math.round(-0.5)) })()`, "-Infinity,-Infinity,Infinity,-Infinity"},
		{"M4", `(function(){ return String(Math.round(NaN))+","+Math.round(Infinity)+","+Math.round(-Infinity)+","+Math.round(Number.MAX_VALUE) })()`, "NaN,Infinity,-Infinity,1.7976931348623157e+308"},
		{"M5", `(function(){ var s=0; for (var i=0;i<1000;i++) s+=Math.round(i/3); return s })()`, "166500"},
		{"M6", `(function(){ var s=0; for (var i=0;i<1000;i++){ s+=Math.round(i-500.5) } return s })()`, "-500"},
		{"M7", `(function(){ var s=0; for (var i=0;i<600;i++){ if(i===300) Math.round=function(){ return 7 }; s+=Math.round(1.4) } return s })()`, "2400"},
		{"M8", `(function(){ return Math.round("2.5")+","+String(Math.round())+","+Math.round(true)+","+String(Math.round(null))+","+String(Math.round("x")) })()`, "3,NaN,1,0,NaN"},
		{"M9", `(function(){ var log=[]; var o={ valueOf:function(){ log.push("v"); return 2.5 } }; var r=Math.round(o); return r+","+log.join("") })()`, "3,v"},
		{"M10", `(function(){ var s=0; for (var i=0;i<800;i++){ s+=Math.round(i%2 ? 1.5 : "2.5") } return s })()`, "2000"},
		{"M11", `(function(){ var m=Math.round; var s=0; for (var i=0;i<600;i++) s+=m(i/4); return s })()`, "45000"},
		{"M12", `(function(){ try { return String(Math.round(1n)) } catch(e){ return e.constructor.name } })()`, "TypeError"},
		{"M13", `(function(){ return Math.round(5e-324)+","+(1/Math.round(-5e-324))+","+Math.round(1e308) })()`, "0,-Infinity,1e+308"},
		{"M14", `(function(){ var s=0; for (var i=0;i<500;i++) s+=Math.round(-i-0.5); return s })()`, "-124750"},
	})
}
