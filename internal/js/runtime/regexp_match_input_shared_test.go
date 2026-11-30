package runtime

import "testing"

// TestRegExpMatchInputIsShared: RegExpBuiltinExec step 24 is CreateDataPropertyOrThrow(A, "input", S) —
// the match result's `input` is S ITSELF, not a copy. A fresh cell per match costs O(M·N) arena
// instead of O(N), which is fatal rather than slow: GC is suppressed for the duration of a host builtin
// (hostCallDepth), so every per-match copy is live at once and the arena error that follows is not a JS
// exception. The subject is threaded as one reSubject through exec/@@match/@@replace/@@split/@@matchAll,
// and a caller that already had a String value shares its cell.
//
// Ablate: put `vm.AllocString(wtf8.Encode(input))` back in buildMatchResult — the first four rows fail
// with "mem: allocation exceeds memory cap".
func TestRegExpMatchInputIsShared(t *testing.T) {
	const try_ = `function t(f) { try { return "" + f() } catch (e) { return "E:" + e.constructor.name } } `
	const line = `var line = "the quick brown fox jumps over the lazy dog "; `
	for _, c := range []struct{ name, src, want string }{
		// ── the four host loops that drive exec repeatedly ───────────────────────────────────
		{"global_replace_over_13k", try_ + line + `t(function () { return line.repeat(300).replace(/o/g, "0").length })`, "13200"},
		{"global_match_over_8k", try_ + `t(function () { return "x".repeat(8000).match(/x/g).length })`, "8000"},
		{"split_over_8k", try_ + `t(function () { return "x".repeat(8000).split(/x/).length })`, "8001"},
		{"match_all_over_8k",
			try_ + `t(function () { var n = 0; for (var r of "x".repeat(8000).matchAll(/x/g)) { n += r.index === 0 ? 1 : 0; n++ } return n })`,
			"8001"},

		// ── NEGATIVE rows: `input` must still be the right STRING, not just cheap ────────────
		{"input_index_and_groups", try_ + `t(function () { var m = /b(c)/.exec("abcd"); return [m.input, m.index, m[0], m[1]].join(",") })`, "abcd,1,bc,c"},
		{"input_equals_subject", try_ + `t(function () { return /b/.exec("abcd").input === "abcd" })`, "true"},
		// A non-string argument is ToString'd, and `input` is that RESULT — a fresh cell, since the
		// caller had no String value to share.
		{"input_of_coerced_number", try_ + `t(function () { var m = /1/.exec(123); return m.input + "," + typeof m.input })`, "123,string"},
		{"input_of_coerced_object", try_ + `t(function () { var m = /q/.exec({toString: function () { return "zzq" }}); return m.input + "," + m.index })`, "zzq,2"},
		{"functional_replacer_gets_subject",
			try_ + `t(function () { var seen = []; "aXbXc".replace(/X/g, function (m, i, s) { seen.push(s); return "-" });
			 return seen.join(",") + "|" + (seen[0] === seen[1]) })`, "aXbXc,aXbXc|true"},
		{"match_all_results_carry_input",
			try_ + `t(function () { var m = [..."aXbX".matchAll(/X/g)]; return m[0].input + "," + m[1].input + "," + (m[0].input === m[1].input) })`,
			"aXbX,aXbX,true"},
		// A user exec is called with S on every iteration — same value each time, and it is the whole
		// subject, not a suffix from lastIndex.
		{"user_exec_called_with_subject",
			try_ + `t(function () { var got = []; var re = /x/g; var n = 0;
			 re.exec = function (s) { got.push(s); return n++ < 2 ? {0: "x", index: n - 1, length: 1} : null };
			 "xx".replace(re, "-"); return got.join(",") + "|" + got.length })`, "xx,xx,xx|3"},
		{"user_exec_no_match", try_ + `t(function () { var re = /x/g; re.exec = function () { return null }; return "ab".replace(re, "-") })`, "ab"},
		// Non-ASCII: the subject is shared as its WTF-8 bytes, so unit indices must still be right.
		{"non_ascii_subject", try_ + `t(function () { return "aéb".match(/./g).join("-") })`, "a-é-b"},
		{"has_indices_still_built", try_ + `t(function () { var m = /(?<d>\d)/d.exec("a1b"); return [m.input, m.index, m.groups.d, m.indices[0].join(":")].join(",") })`, "a1b,1,1,1:2"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
