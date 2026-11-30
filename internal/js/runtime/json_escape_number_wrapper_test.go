package runtime

import "testing"

// Three independent JSON defects, each pinned against node 23.11 and bun 1.3.13 (both agree on every
// `want` below).
//
//  1. jsonParser.string's surrogate-pair lookahead must step over the '\' only: hex4's entry contract
//     is "p.pos sits ON the 'u'". Advancing two characters shifts its window one character right, so
//     either the whole document is a SyntaxError (trailing byte not a hex digit) or a WRONG pair is
//     accepted (window lands in DC00..DFFF) and the string loses a code unit.
//     ABLATION: restore `p.pos += 2` in internal/js/runtime/json.go and the pair rows fail.
//
//  2. jsonParse's number path must not treat every strconv.ParseFloat error as a syntax error: the
//     grammar is validated first, so the only survivor is ErrRange, which arrives with the ±Inf that
//     25.5.1.1 (via 6.1.6.1) asks for. `1e400` is a value, not an error.
//     ABLATION: drop the errors.Is(err, strconv.ErrRange) guard and the "overflow …" rows throw.
//
//  3. SerializeJSONProperty step 4 unwraps exactly [[NumberData]], [[StringData]], [[BooleanData]] and
//     [[BigIntData]]. A Symbol wrapper is an ordinary object that must reach step 10 and serialize as
//     `{}`, not be unwrapped and omitted.
//     ABLATION: add a catch-all `default: v = prim` arm and the "symbol wrapper …" rows fail.
//
// The negative rows pin the number grammar's rejections, the malformed-escape rejections, the
// lone-surrogate WTF-8 preservation and the other three wrapper kinds.
func TestJSONEscapeNumberWrapper(t *testing.T) {
	// Both helpers turn a throw into its constructor name, so a spurious SyntaxError shows up as a
	// mismatched value. units(src) renders JSON.parse(src) as "<length>:<utf16 unit hex>.<…>", so a
	// corrupted string cannot hide behind a same-looking rendering.
	const prelude = `
function units(src) {
  try {
    var s = JSON.parse(src), parts = [];
    for (var i = 0; i < s.length && i < 8; i++) parts.push(s.charCodeAt(i).toString(16));
    return s.length + ":" + parts.join(".");
  } catch (e) { return e.constructor.name; }
}
function guard(f) { try { return String(f()); } catch (e) { return e.constructor.name; } }
`
	cases := []struct {
		name string
		src  string
		want string
	}{
		// ── 1a. surrogate pair: the byte after the low escape decides nothing ────────────────
		{"pair then closing quote", `units('"\\ud83d\\ude00"')`, "2:d83d.de00"},
		{"pair then digit", `units('"\\ud83d\\ude001"')`, "3:d83d.de00.31"},
		{"pair then hex letter", `units('"\\ud83d\\ude00a"')`, "3:d83d.de00.61"},
		{"pair then non-hex letter", `units('"\\ud83d\\ude00g"')`, "3:d83d.de00.67"},
		{"pair then pair", `units('"\\uD834\\uDD1E\\uD834\\uDD1E"')`, "4:d834.dd1e.d834.dd1e"},
		{"pairs among literals", `units('"a\\ud83d\\ude00b\\ud83d\\ude00c"')`, "7:61.d83d.de00.62.d83d.de00.63"},
		{"surrogate pair emoji length", `guard(function () { return JSON.parse('{"name":"Ann \\ud83d\\ude00"}').name.length; })`, "6"},
		{"surrogate pair code point", `guard(function () { return JSON.parse('{"name":"Ann \\ud83d\\ude00"}').name.codePointAt(4).toString(16); })`, "1f600"},

		// U+1DC0 is not a low surrogate, so \uD834 stays lone and the trailing '0' is a third unit; a shifted
		// window would read "DC00" and forge a pair.
		{"high + U+1DC0 + '0'", `units('"\\uD834\\u1DC00"')`, "3:d834.1dc0.30"},

		// ── negatives for 1: a high surrogate NOT followed by a low one stays lone (WTF-8) ────
		{"lone high at end", `units('"\\ud83d"')`, "1:d83d"},
		{"lone high then literal", `units('"\\ud83dx"')`, "2:d83d.78"},
		{"high then high", `units('"\\ud83d\\ud83d"')`, "2:d83d.d83d"},
		{"high then non-u escape", `units('"\\ud83d\\n"')`, "2:d83d.a"},
		{"high then escaped backslash + u", `units('"\\ud83d\\\\u"')`, "3:d83d.5c.75"},
		{"lone low", `units('"\\ude00"')`, "1:de00"},
		{"low then high (unpaired order)", `units('"\\ude00\\ud83d"')`, "2:de00.d83d"},
		{"plain BMP escapes", `units('"\\u0041\\u0042"')`, "2:41.42"},

		// ── negatives for 1: a malformed second escape still rejects the document ─────────────
		{"second escape non-hex", `guard(function () { return JSON.parse('"\\ud83d\\uZZZZ"'); })`, "SyntaxError"},
		{"second escape truncated", `guard(function () { return JSON.parse('"\\ud83d\\ude0"'); })`, "SyntaxError"},
		{"second escape empty", `guard(function () { return JSON.parse('"\\ud83d\\u"'); })`, "SyntaxError"},
		{"first escape non-hex", `guard(function () { return JSON.parse('"\\uZZZZ"'); })`, "SyntaxError"},
		{"first escape truncated", `guard(function () { return JSON.parse('"\\u12"'); })`, "SyntaxError"},

		// ── 2. a number whose value overflows is Infinity, not a syntax error ────────────────
		{"overflow positive", `guard(function () { return JSON.parse("1e400"); })`, "Infinity"},
		{"overflow negative", `guard(function () { return JSON.parse("-1e400"); })`, "-Infinity"},
		{"overflow just past max", `guard(function () { return JSON.parse("1e309"); })`, "Infinity"},
		{"overflow by rounding", `guard(function () { return JSON.parse("1.7976931348623159e308"); })`, "Infinity"},
		{"overflow huge exponent", `guard(function () { return JSON.parse("1e99999999999999999999"); })`, "Infinity"},
		{"overflows nested in an array", `guard(function () { return JSON.parse("[1e400,-1e400,1e-400]").join(","); })`, "Infinity,-Infinity,0"},

		// ── negatives for 2: in-range, underflow and the grammar's rejections are untouched ───
		{"max double exact", `guard(function () { return JSON.parse("1.7976931348623157e308"); })`, "1.7976931348623157e+308"},
		{"underflow to zero", `guard(function () { return JSON.parse("1e-400"); })`, "0"},
		{"negative zero preserved", `guard(function () { return Object.is(JSON.parse("-0"), -0); })`, "true"},
		{"negative underflow keeps its sign", `guard(function () { return Object.is(JSON.parse("-1e-1000"), -0); })`, "true"},
		{"denormal survives", `guard(function () { return JSON.parse("1e-323"); })`, "1e-323"},
		{"big integer literal", `guard(function () { return JSON.parse("123456789012345678901234567890"); })`, "1.2345678901234568e+29"},
		{"bare exponent rejected", `guard(function () { return JSON.parse("1e"); })`, "SyntaxError"},
		{"exponent sign only rejected", `guard(function () { return JSON.parse("1e+"); })`, "SyntaxError"},
		{"leading zero rejected", `guard(function () { return JSON.parse("01"); })`, "SyntaxError"},
		{"leading plus rejected", `guard(function () { return JSON.parse("+1"); })`, "SyntaxError"},
		{"bare fraction rejected", `guard(function () { return JSON.parse(".5"); })`, "SyntaxError"},
		{"trailing point rejected", `guard(function () { return JSON.parse("1."); })`, "SyntaxError"},
		{"Infinity literal rejected", `guard(function () { return JSON.parse("Infinity"); })`, "SyntaxError"},

		// ── 3. a Symbol wrapper is an ordinary object: step 10, not step 4 ───────────────────
		{"symbol wrapper as member", `String(JSON.stringify({a: Object(Symbol("k"))}))`, `{"a":{}}`},
		{"symbol wrapper as element", `String(JSON.stringify([Object(Symbol())]))`, `[{}]`},
		{"symbol wrapper at top level", `String(JSON.stringify(Object(Symbol())))`, `{}`},
		{"symbol wrapper own props serialize", `var o = Object(Symbol()); o.z = 1; String(JSON.stringify({a: o}))`, `{"a":{"z":1}}`},
		{"symbol wrapper toJSON still runs", `var o = Object(Symbol()); o.toJSON = function () { return "J"; }; String(JSON.stringify({a: o}))`, `{"a":"J"}`},

		// ── negatives for 3: the four slots step 4 DOES list keep unwrapping ─────────────────
		{"symbol primitive still omitted", `String(JSON.stringify(Symbol()))`, "undefined"},
		{"number wrapper unwraps", `String(JSON.stringify({a: Object(1)}))`, `{"a":1}`},
		{"number wrapper honours valueOf", `var n = Object(5); n.valueOf = function () { return 9; }; String(JSON.stringify({a: n}))`, `{"a":9}`},
		{"NaN wrapper is null", `String(JSON.stringify(Object(NaN)))`, "null"},
		{"string wrapper unwraps", `String(JSON.stringify({a: Object("s")}))`, `{"a":"s"}`},
		{"string wrapper honours toString", `var s = Object("q"); s.toString = function () { return "Z"; }; String(JSON.stringify({a: s}))`, `{"a":"Z"}`},
		{"boolean wrapper unwraps", `String(JSON.stringify({a: Object(true), b: Object(false)}))`, `{"a":true,"b":false}`},
		{"bigint wrapper still throws", `guard(function () { return JSON.stringify({d: Object(2n)}); })`, "TypeError"},

		// ── end to end: parse, re-stringify, re-parse an emoji document ──────────────────────
		{"emoji roundtrip", `guard(function () {
			var s = JSON.parse('{"name":"Ann \\ud83d\\ude00","n":[1,2]}');
			return JSON.parse(JSON.stringify(s)).name.length + "/" + encodeURIComponent(s.name);
		})`, "6/Ann%20%F0%9F%98%80"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalString(t, prelude+tc.src); got != tc.want {
				t.Errorf("%s\n  got  %q\n  want %q", tc.src, got, tc.want)
			}
		})
	}
}
