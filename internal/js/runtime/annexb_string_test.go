package runtime

import "testing"

// TestAnnexBStringSurface: Annex B's legacy string surface (annexb_string.go): the global escape/unescape (B.2.1),
// the trimLeft/trimRight aliases and the thirteen HTML methods (B.2.2).
func TestAnnexBStringSurface(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"trim_aliases",
			`JSON.stringify(["  \t x y \n ".trimLeft(), "  \t x y \n ".trimRight(), " z ".trimLeft(), "".trimRight()]);`,
			`["x y \n ","  \t x y","z ",""]`},

		{"escape",
			`var esc = escape;` + "\n" +
				`[esc("abcXYZ019_@*+-./"), esc(" !\"#$%&'()"), esc("\u0000\u00FF\u0100\uFFFF"), esc("\uD83D\uDE00"), esc(123), esc()].join("|");`,
			`abcXYZ019_@*+-./|%20%21%22%23%24%25%26%27%28%29|%00%FF%u0100%uFFFF|%uD83D%uDE00|123|undefined`},
		// unescape is forgiving: only a well-formed %XX / %uXXXX decodes, everything else is copied through.
		{"unescape",
			`[unescape("%41%42"), unescape("%u0041"), unescape("%zz"), unescape("%u00"), unescape("%"),` +
				` unescape("a%20b"), unescape("%u{41}"), unescape("%4"), unescape("100%"), unescape()].join("|");`,
			`AB|A|%zz|%u00|%|a b|%u{41}|%4|100%|undefined`},
		// The %u guard is length-only: an escape ending at the last unit decodes, and non-hex digits do not retry as %XX. U+1234 is reported by code unit to keep this table ASCII.
		{"unescape_edges",
			`var u = unescape;` + "\n" +
				`[u("%uZZZZ"), u("%u12345").charCodeAt(0) + "," + u("%u12345").charCodeAt(1), u("a%u0041"),` +
				` u("%u004"), u("%4a"), u("%%41")].join("|");`,
			`%uZZZZ|4660,53|aA|%u004|J|%A`},
		{"escape_roundtrip",
			`var out = ""; var i = 0;` + "\n" +
				`while (i < 300) { out += unescape(escape(String.fromCharCode(i))) === String.fromCharCode(i) ? "" : ("!" + i); i++; }` + "\n" +
				`out === "" ? "ok" : out;`,
			"ok"},
		// escape and unescape work in chunks of the input: sequences and %u escapes straddle every chunk edge here.
		{"chunk_edges",
			`var bad = [];` + "\n" +
				`for (var p = 995; p < 1031; p++) { var a = "a".repeat(p);` + "\n" +
				`  if (escape(a + "é😀Ā") !== a + "%E9%uD83D%uDE00%u0100") bad.push("e" + p);` + "\n" +
				`  var u = unescape(a + "%u0041%42%uD83D%uDE00é");` + "\n" +
				`  if (u !== a + "AB😀é" || u.codePointAt(p + 2) !== 0x1F600) bad.push("u" + p); }` + "\n" +
				`bad.length ? bad.join(",") : "ok";`,
			"ok"},

		{"html_methods",
			`var s = "T"; [s.anchor("n"), s.big(), s.blink(), s.bold(), s.fixed(), s.fontcolor("c"), s.fontsize(3),` +
				` s.italics(), s.link("u"), s.small(), s.strike(), s.sub(), s.sup()].join("");`,
			`<a name="n">T</a><big>T</big><blink>T</blink><b>T</b><tt>T</tt><font color="c">T</font>` +
				`<font size="3">T</font><i>T</i><a href="u">T</a><small>T</small><strike>T</strike><sub>T</sub><sup>T</sup>`},
		// Only the attribute value is escaped, and only its double quotes; undefined/null become strings.
		{"html_attribute_escaping",
			`["x".anchor('a"b"c'), "y".link('h"h'), "z".fontcolor(undefined), "w".fontsize(null),` +
				` String.prototype.bold.call({toString: function(){ return "O"; }})].join("|");`,
			`<a name="a&quot;b&quot;c">x</a>|<a href="h&quot;h">y</a>|<font color="undefined">z</font>|<font size="null">w</font>|<b>O</b>`},
		{"html_receiver_coercion",
			`var r = [];` + "\n" +
				`try { String.prototype.anchor.call(null, "a"); r.push("no"); } catch (e) { r.push(e.constructor.name); }` + "\n" +
				`try { String.prototype.trimLeft.call(undefined); r.push("no"); } catch (e) { r.push(e.constructor.name); }` + "\n" +
				`r.push(String.prototype.anchor.call(7, "q"));` + "\n" +
				`r.join("|");`,
			`TypeError|TypeError|<a name="q">7</a>`},

		// The aliases are the same objects, the HTML methods take 1 argument only with an attribute, all non-enumerable.
		{"property_shape",
			`[String.prototype.trimLeft === String.prototype.trimStart, String.prototype.trimRight === String.prototype.trimEnd,` +
				` String.prototype.trimLeft.name, String.prototype.anchor.length, String.prototype.big.length,` +
				` String.prototype.anchor.name, escape.length, escape.name,` +
				` Object.prototype.propertyIsEnumerable.call(String.prototype, "anchor"),` +
				` Object.prototype.propertyIsEnumerable.call(globalThis, "escape")].join("|");`,
			`true|true|trimStart|1|0|anchor|1|escape|false|false`},

		{"trim_originals", `JSON.stringify([" a ".trimStart(), " a ".trimEnd(), " a ".trim(), "abcdef".substr(1, 3)]);`,
			`["a "," a","a","bcd"]`},
		{"uri_functions_unchanged", `[encodeURIComponent("a b/c"), decodeURIComponent("a%20b"), encodeURI("a b/c")].join("|");`,
			`a%20b%2Fc|a b|a%20b/c`},
		// The URI functions work in chunks of the input too.
		{"uri_chunk_edges",
			`var bad = [];` + "\n" +
				`for (var p = 990; p < 1031; p++) { var a = "a".repeat(p);` + "\n" +
				`  if (encodeURIComponent(a + "é😀/") !== a + "%C3%A9%F0%9F%98%80%2F") bad.push("e" + p);` + "\n" +
				`  var d = decodeURIComponent(a + "%F0%9F%98%80%C3%A9%41");` + "\n" +
				`  if (d !== a + "😀éA" || d.codePointAt(p) !== 0x1F600) bad.push("d" + p);` + "\n" +
				`  if (decodeURI(a + "%2F%F0%9F%98%80") !== a + "%2F😀") bad.push("r" + p);` + "\n" +
				`  try { decodeURIComponent(a + "%F0%9F%98"); bad.push("t" + p); } catch (e) { if (!(e instanceof URIError)) bad.push("x" + p); } }` + "\n" +
				`bad.length ? bad.join(",") : "ok";`,
			"ok"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
