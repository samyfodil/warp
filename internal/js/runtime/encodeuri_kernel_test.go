package runtime

import "testing"

// TestEncodeURIComponentKernel: encodeURIComponent of a String with nothing to escape answers itself in
// machine code (every unreserved byte, the empty string, a flattened rope), and hands off a string
// with a byte to escape, non-ASCII text, a lone surrogate (URIError) and a non-string. The want is
// what node v26 prints.
func TestEncodeURIComponentKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"encodeuri", `(function () {
var out = [], i, t = 0;
var ss = ["abc", "A-Z_a.z~0!9*'()", "", "has space", "a/b", "q?x=1&y=2", "caf\u00e9", "\ud83d\ude00", "%41", "plus+", "hash#", "tab\t", "\u007f", "comma,semi;colon:at@", "under_score-dash.dot"];
for (i = 0; i < 300; i++) t += encodeURIComponent(ss[i % ss.length]).length;
out.push(t);
for (i = 0; i < ss.length; i++) out.push(encodeURIComponent(ss[i]));
var cons = "seg"; for (i = 0; i < 3; i++) cons += i; out.push(encodeURIComponent(cons), encodeURIComponent(cons + " x"));
out.push(encodeURIComponent(12), encodeURIComponent(true), encodeURIComponent(null), encodeURIComponent(), encodeURIComponent({toString: function () { return "o k"; }}));
try { encodeURIComponent("\ud800"); } catch (e) { out.push(e.constructor.name); }
var k = "plain"; out.push(encodeURIComponent(k) === k, encodeURIComponent("a", "b"));
return JSON.stringify(out);
})()`,
		`[2960,"abc","A-Z_a.z~0!9*'()","","has%20space","a%2Fb","q%3Fx%3D1%26y%3D2","caf%C3%A9","%F0%9F%98%80","%2541","plus%2B","hash%23","tab%09","%7F","comma%2Csemi%3Bcolon%3Aat%40","under_score-dash.dot","seg012","seg012%20x","12","true","null","undefined","o%20k","URIError",true,"a"]`}})
}
