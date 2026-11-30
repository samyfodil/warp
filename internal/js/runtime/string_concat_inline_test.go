package runtime

import "testing"

// TestSmallConcatInline: a string `+` whose result is under ConsThreshold bump-allocates the flat cell
// and copies both operands in generated code (compile/lower_ops.go emitAddConcat). The service is still
// taken for an empty right operand (C3), a right operand beginning with a lone low surrogate (C4: the
// pair must be joined canonically, or it is not === to its literal), and a full heap (C10). Covered too:
// an empty left operand (C2), a lone high surrogate before an ASCII byte (C5), multi-byte content (C6),
// both sides of the flat/cons boundary (C7), dst aliasing either operand (C8, C9), a number operand
// (C11), the result as a property key (C12), and charCodeAt on the fresh cell (C13). Every value is
// node's, inside a function so native compiles it.
func TestSmallConcatInline(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"C1", `(function(){ var p="ab", q="cd", n=0, r; for (var i=0;i<1000;i++){ r=p+q; n+=r.length; var t=p; p=q; q=t } return n+r })()`, "4000cdab"},
		{"C2", `(function(){ var a="", b="xy"; return a+b })()`, "xy"},
		{"C3", `(function(){ var a="xy", b=""; return a+b })()`, "xy"},
		{"C4", `(function(){ var a="\uD834", b="\uDF06"; var s=a+b; return (s==="\u{1D306}")+","+s.length })()`, "true,2"},
		{"C5", `(function(){ var a="\uD834", b="a"; var s=a+b; return s.length+","+s.charCodeAt(0)+","+s.charCodeAt(1) })()`, "2,55348,97"},
		{"C6", `(function(){ var a="é", b="ü"; return (a+b==="éü")+","+(a+b).length })()`, "true,2"},
		{"C7", `(function(){ var a="aaaaaaaaaaaaaaa", b="bbbbbbbbbbbbbbbb", c="c"; var s=a+b, u=s+c; return s.length+","+u.length+","+(u===a+b+c)+","+u.slice(14,17) })()`, "31,32,true,abb"},
		{"C8", `(function(){ var s=""; for (var i=0;i<10;i++) s=s+("x"+i); return s })()`, "x0x1x2x3x4x5x6x7x8x9"},
		{"C9", `(function(){ var p="a", q="b"; for (var i=0;i<4;i++) q=p+q; return q })()`, "aaaab"},
		{"C10", `(function(){ var p="ab", q="cd", n=0; for (var i=0;i<1000000;i++){ var r=p+q; n+=r.charCodeAt(i&3) } return n })()`, "98500000"},
		{"C11", `(function(){ var a="a", n=12; return a+n })()`, "a12"},
		{"C12", `(function(){ var o={ab:7}, a="a", b="b"; return o[a+b] })()`, "7"},
		{"C13", `(function(){ var a="ab", b="cd"; return (a+b).charCodeAt(3) })()`, "100"},
	})
}
