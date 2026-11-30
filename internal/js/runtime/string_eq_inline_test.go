package runtime

import "testing"

// Strict and loose equality between two heap strings compare two FLAT cells inline (OpStrEq, lengths
// first) and send a rope on either side to the oracle, which flattens (compile/lower_ops.go). Covered:
// equal and unequal contents, a length difference, empty strings, the rope case (E5), a surrogate pair built from two halves against the literal (E6: the flatten canonicalises
// the pair), !==/==/!= (E7), a warm loop (E8), and a slice's fresh cell against a literal (E9). Every
// value is node's, inside a function so native compiles it.
func TestStringEqualityInline(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"E1", `(function(){ var a="hello_world_x", b="hello_world_x"; return a===b })()`, "true"},
		{"E2", `(function(){ var a="hello_world_x", b="hello_world_y"; return a===b })()`, "false"},
		{"E3", `(function(){ var a="ab", b="abc"; return a===b })()`, "false"},
		{"E4", `(function(){ var a="", b=""; return a===b })()`, "true"},
		{"E5", `(function(){ var p=""; for (var i=0;i<4;i++) p+="abcdefghij"; var a=p+"x", b=p+"x"; return a===b })()`, "true"},
		{"E6", `(function(){ var a="\uD83D"+"\uDE00", b="😀"; return a===b })()`, "true"},
		{"E7", `(function(){ var a="abc", b="abd"; return (a!==b)+","+(a==b)+","+(a!=b) })()`, "true,false,true"},
		{"E8", `(function(){ var a="hello_world_x", b="hello_world_x", c="hello_world_y", n=0; for (var i=0;i<1000;i++){ if(a===b) n++; var t=b; b=c; c=t } return n })()`, "500"},
		{"E9", `(function(){ var s="abc"; var a=s.slice(0,2), b="ab"; return a===b })()`, "true"},
	})
}
