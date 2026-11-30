package runtime

import "testing"

// toLowerCase / toUpperCase take a byte loop for an all-ASCII string (asciiCase) and the full Unicode
// mapping otherwise; the rows cross that boundary. Every `want` is what node prints.
func TestStringCaseASCIIFastPath(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"mixed", `(function(){ var xs=["Hello World","abc","ABC","","123 !@#","MiXeD-Case_09","straße","ΣΑΣ","İstanbul","étÉ"]; return JSON.stringify(xs.map(function(s){ return s.toLowerCase()+"|"+s.toUpperCase(); })); })()`,
			`["hello world|HELLO WORLD","abc|ABC","abc|ABC","|","123 !@#|123 !@#","mixed-case_09|MIXED-CASE_09","straße|STRASSE","σας|ΣΑΣ","i̇stanbul|İSTANBUL","été|ÉTÉ"]`},
		{"unchanged_identity", `(function(){ var s="abc"; return (s.toLowerCase()===s)+" "+Object.is(s.toUpperCase().toLowerCase(), s); })()`, "true true"},
		{"coerced", `(function(){ return String.prototype.toLowerCase.call(123)+String.prototype.toUpperCase.call(true); })()`, "123TRUE"},
		{"loop", `(function(){ var n=0; for(var i=0;i<300;i++){ var s="  Hello World "+i; n+=s.trim().toLowerCase().indexOf("world")+s.toUpperCase().length; } return n; })()`, "6790"},
	})
}

// trim / trimStart / trimEnd and the strView methods read a String receiver in place
// (coerceThisView). Every `want` is what node prints.
func TestStringViewMethods(t *testing.T) {
	src := `(function(){ var r=[]; ["  a b  ","x","","\u00a0\ufeff z \n","\u2028ä\u2029","   "].forEach(function(s){ r.push(JSON.stringify([s.trim(), s.trimStart(), s.trimEnd()])); }); var t="ok"; r.push(t.trim()===t, String.prototype.trim.call(12), "  π  ".indexOf("π"), "héllo".slice(1,3), "héllo".charCodeAt(1)); return r.join("|"); })()`
	runTierStringCases(t, []tierStringCase{{"trim_view", src, "[\"a b\",\"a b  \",\"  a b\"]|[\"x\",\"x\",\"x\"]|[\"\",\"\",\"\"]|[\"z\",\"z \\n\",\"\u00a0\ufeff z\"]|[\"ä\",\"ä\u2029\",\"\u2028ä\"]|[\"\",\"\",\"\"]|true|12|2|él|233"}})
}
