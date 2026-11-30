package runtime

import "testing"

// RegExp(pattern, flags) over a REGEXP-LIKE pattern (truthy @@match, no [[RegExpMatcher]] slot) reads
// both properties in 22.2.4.1 step 5 and passes them on as VALUES. RegExpInitialize (22.2.3.1) steps 1-2
// map an absent one to the empty String, and step 8 does both ToStrings only after both Gets.
func TestRegExpLikeAbsentSourceAndFlags(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		// an absent `flags` is the empty flag string — not ToString(undefined).
		{"an absent flags is no flags", `
			var duck = { [Symbol.match]: true, source: "\\d+" };
			var r = new RegExp(duck);
			"a12b".replace(r, "#") + "," + r.flags.length;`, "a#b,0"},
		// an absent `source` is the empty pattern, which `source` reports as "(?:)".
		{"an absent source is the empty pattern", `
			var b = new RegExp({ [Symbol.match]: true, flags: "gi" });
			var c = new RegExp({ [Symbol.match]: true });
			b.source + "/" + b.flags + "," + c.source + "/" + c.flags;`, "(?:)/gi,(?:)/"},
		// step 5 does BOTH Gets before step 8 does either ToString.
		{"both properties are read before either is coerced", `
			var log = "";
			var duck = {
				[Symbol.match]: true,
				get source() { log += "S"; return { toString: function () { log += "s"; throw new RangeError("boom"); } }; },
				get flags() { log += "F"; return "g"; }
			};
			try { new RegExp(duck); } catch (e) { log += "!" + e.constructor.name; }
			log;`, "SFs!RangeError"},

		// ── NEGATIVE ROWS: only an UNDEFINED value is elided; everything else still coerces ───────
		{"a present source and flags are still ToString'd", `
			var duck = { [Symbol.match]: true, source: "a+", flags: "gi" };
			var x = new RegExp(duck);
			var y = new RegExp(duck, "m");
			[x.source, x.flags, y.source, y.flags].join("|");`, "a+|gi|a+|m"},
		// null is NOT undefined: RegExpInitialize step 1 coerces it, giving the pattern /null/. An
		// explicit `undefined` property value is indistinguishable from an absent one, and a non-string
		// source still goes through ToString.
		{"null and objects still coerce, explicit undefined does not", `
			var a = new RegExp({ [Symbol.match]: true, source: undefined, flags: undefined });
			var b = new RegExp({ [Symbol.match]: true, source: null });
			var c = new RegExp({ [Symbol.match]: true, source: { toString: function () { return "a+"; } } });
			var d = new RegExp({ [Symbol.match]: true, source: "a" }, "y");
			[a.source, a.flags, b.source, c.source, d.source, d.flags].join("|");`, "(?:)||null|a+|a|y"},
		// The two sibling branches of the same switch: a real RegExp (via [[OriginalSource]]/
		// [[OriginalFlags]]) and a plain pattern argument. Neither goes through the edited code.
		{"the internal-slot and plain-argument branches are unchanged", `
			var a = new RegExp("a+", "gi");
			var b = new RegExp(/b+/m);
			var c = new RegExp(/c+/m, "y");
			var d = new RegExp();
			[a.source, a.flags, b.source, b.flags, c.source, c.flags, d.source, d.flags].join("|");`,
			"a+|gi|b+|m|c+|y|(?:)|"},
		{"a regexp-like still matches what its source says", `
			var r = new RegExp({ [Symbol.match]: true, source: "b" });
			"abc".replace(r, "#") + "," + "undefined".replace(r, "#");`, "a#c,undefined"},
	})
}
