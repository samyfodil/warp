package runtime

import "testing"

// TestConcatTemplateKernel: untagged template literals, which handConcatTemplate joins in machine
// code when every part is ASCII and the result is short, and every case it hands off: a non-ASCII
// segment or substitution, a surrogate pair split across a seam, a long result, a rope substitution,
// eight substitutions; distinct segments in both packed registers, empty parts, number and object
// substitutions, a flattened rope, a result used as a property key, and an accumulating loop. The
// `want` is what node v26.0.0 prints.
func TestConcatTemplateKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"template", "(function(){\nvar out = [];\nvar s = \"abc\", n = 42, e = \"\";\nfor (var i = 0; i < 300; i++) { var t1 = `a${s}b${i}c`; var t2 = `${s}${s}`; var t3 = `${e}`; var t4 = `x${e}y`; }\nout.push(t1, t2, \"[\" + t3 + \"]\", t4, String(t2 === \"abcabc\"));\nout.push(`${n}-${-0}-${1.5}-${NaN}-${true}-${null}-${undefined}`);\nout.push(`\u00e9${s}`, `${s}\u00fc${s}`, `\\uD834${\"\\uDF06\"}`.length + \"|\" + (`\\uD834${\"\\uDF06\"}` === \"\\u{1D306}\"));\nvar hi = \"\\uD834\", lo = \"\\uDF06\"; out.push(String(`${hi}${lo}` === \"\\u{1D306}\"), `${hi}${lo}`.codePointAt(0).toString(16));\nvar big = \"x\".repeat(300); out.push(`[${big}]`.length + \"\");\nvar k1 = \"k\".repeat(1021); out.push(`<${k1}>`.length + \"|\" + `<${k1}|${e}`.length + \"|\" + `<${k1}>`.slice(-3) + \"|\" + `${k1}${k1}`.length);\nvar mid = \"y\".repeat(100); out.push(`${mid}|${mid}`.length + \"|\" + `${mid}|${mid}`.charCodeAt(100));\nvar rope = \"a\".repeat(20) + \"b\".repeat(20); out.push(`<${rope}>`);\nvar rope2 = rope + \"c\"; var f = rope2.length; out.push(`(${rope2})`);\nvar o = {toString() { return \"T\"; }}; out.push(`${o}${o}`);\nout.push(`${1}${2}${3}${4}${5}${6}${7}`, `${1}${2}${3}${4}${5}${6}${7}${8}`);\nfor (var q = 0; q < 3; q++) out.push(`a${q}b${s}c${q}d${s}e${q}f${s}g${q}h`, `<${q}|${s}>`);\nvar keyed = {}; keyed[`k${s}`] = 1; out.push(String(keyed.kabc), String(`k${s}` in keyed));\nvar u = `${s}`; out.push(String(u.charCodeAt(1)), String(u === s));\nvar acc = \"\"; for (var j = 0; j < 40; j++) acc = `${acc}${j % 10}`; out.push(acc, String(acc.length));\nreturn out.join(\"\\n\");\n})()",
		"aabcb299c\nabcabc\n[]\nxy\ntrue\n42-0-1.5-NaN-true-null-undefined\n\u00e9abc\nabc\u00fcabc\n2|true\ntrue\n1d306\n302\n1023|1023|kk>|2042\n201|124\n<aaaaaaaaaaaaaaaaaaaabbbbbbbbbbbbbbbbbbbb>\n(aaaaaaaaaaaaaaaaaaaabbbbbbbbbbbbbbbbbbbbc)\nTT\n1234567\n12345678\na0babcc0dabce0fabcg0h\n<0|abc>\na1babcc1dabce1fabcg1h\n<1|abc>\na2babcc2dabce2fabcg2h\n<2|abc>\n1\ntrue\n98\ntrue\n0123456789012345678901234567890123456789\n40"}})
}
