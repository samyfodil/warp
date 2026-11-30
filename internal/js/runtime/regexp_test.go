package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Slice 1 smoke: RegExp literals, exec/test, captures, named groups, global/sticky lastIndex,
// flags/source getters, new RegExp, backrefs, lookaround. Each case evaluates to a number.
func TestRegExpCore(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"exec index", `/a(b)c/.exec("xabcy").index`, 1},
		{"exec whole", `/a(b)c/.exec("xabcy")[0] === "abc" ? 1 : 0`, 1},
		{"exec capture", `/a(b)c/.exec("xabcy")[1] === "b" ? 1 : 0`, 1},
		{"exec no match null", `/z/.exec("abc") === null ? 1 : 0`, 1},
		{"exec length", `/a(b)(c)/.exec("abc").length`, 3},
		{"unmatched group undefined", `/(a)|(b)/.exec("a")[2] === undefined ? 1 : 0`, 1},
		{"test true", `/\d+/.test("a123") ? 1 : 0`, 1},
		{"test false", `/\d+/.test("abc") ? 1 : 0`, 0},
		{"named group", `/(?<yr>\d+)/.exec("a42").groups.yr === "42" ? 1 : 0`, 1},
		{"groups undefined when none", `/\d+/.exec("a42").groups === undefined ? 1 : 0`, 1},
		{"global lastIndex advances", `var r = /\d/g; r.exec("a1b2"); r.exec("a1b2"); r.lastIndex`, 4},
		{"global resets at end", `var r = /\d/g; r.exec("1"); r.exec("1"); r.lastIndex`, 0},
		{"sticky matches at lastIndex", `var r = /\d/y; r.lastIndex = 1; r.exec("a1")[0] === "1" ? 1 : 0`, 1},
		{"sticky fails off position", `/\d/y.exec("a1") === null ? 1 : 0`, 1},
		{"ignoreCase", `/abc/i.test("ABC") ? 1 : 0`, 1},
		{"multiline anchor", `/^b/m.test("a\nb") ? 1 : 0`, 1},
		{"dotAll", `/a.b/s.test("a\nb") ? 1 : 0`, 1},
		{"flags getter order", `/a/gi.flags === "gi" ? 1 : 0`, 1},
		{"source getter", `/abc/.source === "abc" ? 1 : 0`, 1},
		{"empty source", `new RegExp("").source === "(?:)" ? 1 : 0`, 1},
		{"global getter", `/a/g.global ? 1 : 0`, 1},
		{"sticky getter false", `/a/g.sticky ? 1 : 0`, 0},
		{"toString", `/ab/gi.toString() === "/ab/gi" ? 1 : 0`, 1},
		{"new RegExp from string", `new RegExp("a+", "g").exec("baaa")[0] === "aaa" ? 1 : 0`, 1},
		{"new RegExp copies regexp", `new RegExp(/x/i).flags === "i" ? 1 : 0`, 1},
		{"new RegExp flag override", `new RegExp(/x/i, "g").flags === "g" ? 1 : 0`, 1},
		{"backreference", `/(.)\1/.test("aa") ? 1 : 0`, 1},
		{"backreference no", `/(.)\1/.test("ab") ? 1 : 0`, 0},
		{"lookahead", `/a(?=b)/.test("ab") ? 1 : 0`, 1},
		{"lookahead neg", `/a(?!b)/.test("ab") ? 1 : 0`, 0},
		{"lookbehind", `/(?<=a)b/.exec("ab")[0] === "b" ? 1 : 0`, 1},
		{"instanceof RegExp", `/x/ instanceof RegExp ? 1 : 0`, 1},
		{"lastIndex initial 0", `/x/.lastIndex`, 0},
		{"bad flags throws", `var r; try { new RegExp("x", "gg"); r = 0 } catch (e) { r = e instanceof SyntaxError ? 1 : 0 } r`, 1},
	}
	runRegexpCases(t, cases)
}

// Slice 2: String.prototype.match/search/split/replace/replaceAll dispatching to the RegExp @@ protocols.
func TestRegExpStringIntegration(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"match non-global", `"abc".match(/b/)[0] === "b" ? 1 : 0`, 1},
		{"match non-global index", `"abc".match(/b/).index`, 1},
		{"match global count", `"a1b2c3".match(/\d/g).length`, 3},
		{"match global no match null", `"abc".match(/\d/g) === null ? 1 : 0`, 1},
		{"match string arg coerced", `"abc".match("b")[0] === "b" ? 1 : 0`, 1},
		{"match no arg", `"abc".match()[0] === "" ? 1 : 0`, 1},
		{"search found", `"abcdef".search(/d/)`, 3},
		{"search not found", `"abc".search(/z/)`, -1},
		{"search string arg", `"abc".search("c")`, 2},
		{"replace regex first", `"a1b2".replace(/\d/, "#") === "a#b2" ? 1 : 0`, 1},
		{"replace regex global", `"a1b2".replace(/\d/g, "#") === "a#b#" ? 1 : 0`, 1},
		{"replace capture refs", `"John Smith".replace(/(\w+)\s(\w+)/, "$2 $1") === "Smith John" ? 1 : 0`, 1},
		{"replace named group", `"2020".replace(/(?<y>\d+)/, "$<y>!") === "2020!" ? 1 : 0`, 1},
		{"replace function", `"a1b2".replace(/\d/g, function (m) { return "[" + m + "]"; }) === "a[1]b[2]" ? 1 : 0`, 1},
		{"replace dollar-amp", `"abc".replace(/b/, "[$&]") === "a[b]c" ? 1 : 0`, 1},
		{"replace empty global", `"abc".replace(/(?:)/g, "-") === "-a-b-c-" ? 1 : 0`, 1},
		{"replaceAll regex global", `"a1b2".replaceAll(/\d/g, "#") === "a#b#" ? 1 : 0`, 1},
		{"replaceAll non-global throws", `var r; try { "a".replaceAll(/x/, "y"); r = 0 } catch (e) { r = e instanceof TypeError ? 1 : 0 } r`, 1},
		{"split regex count", `"a1b2c".split(/\d/).length`, 3},
		{"split regex elem", `"a1b2c".split(/\d/)[1] === "b" ? 1 : 0`, 1},
		{"split regex captures", `"a1b2".split(/(\d)/).length`, 5},
		{"split regex captures elem", `"a1b2".split(/(\d)/)[1] === "1" ? 1 : 0`, 1},
		{"split limit", `"a1b2c3".split(/\d/, 2).length`, 2},
	}
	runRegexpCases(t, cases)
}

// Unicode property escapes \p{...} (Unicode 17 data via vendored regexp2 + generated tables).
func TestRegExpPropertyEscapes(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"gc long name", `/\p{Letter}/u.test("a") ? 1 : 0`, 1},
		{"gc short name", `/\p{L}/u.test("a") ? 1 : 0`, 1},
		{"gc= form", `/\p{gc=Letter}/u.test("a") ? 1 : 0`, 1},
		{"General_Category= form", `/\p{General_Category=L}/u.test("a") ? 1 : 0`, 1},
		{"gc specific Lu", `/\p{Lu}/u.test("A") ? 1 : 0`, 1},
		{"gc Lu rejects lower", `/\p{Lu}/u.test("a") ? 1 : 0`, 0},
		{"Script=", `/\p{Script=Greek}/u.test("α") ? 1 : 0`, 1},
		{"Script= short alias", `/\p{Script=Latn}/u.test("a") ? 1 : 0`, 1},
		{"Script_Extensions=", `/\p{scx=Latin}/u.test("a") ? 1 : 0`, 1},
		{"binary Alphabetic", `/\p{Alphabetic}/u.test("a") ? 1 : 0`, 1},
		{"binary White_Space", `/\p{White_Space}/u.test(" ") ? 1 : 0`, 1},
		{"binary alias WSpace", `/\p{WSpace}/u.test(" ") ? 1 : 0`, 1},
		{"binary ASCII", `/\p{ASCII}/u.test("é") ? 1 : 0`, 0},
		{"binary Emoji astral", `/\p{Emoji}/u.test("\u{1F600}") ? 1 : 0`, 1},
		{"negation \\P", `/\P{Letter}/u.test("1") ? 1 : 0`, 1},
		{"in char class", `/^[\p{L}\p{N}]+$/u.test("abc123") ? 1 : 0`, 1},
		{"unicode 16 letter (Garay)", `/\p{Letter}/u.test("\u{10D50}") ? 1 : 0`, 1}, // Go stdlib v15 lacks this
		{"match returns char", `"a1b".match(/\p{L}/gu).length`, 2},
	}
	runRegexpCases(t, cases)
}

// d (indices), @@species, strict lastIndex, u-mode AdvanceStringIndex.
func TestRegExpPolish(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"indices start", `/b/d.exec("abc").indices[0][0]`, 1},
		{"indices end", `/b/d.exec("abc").indices[0][1]`, 2},
		{"indices capture", `/(b)(c)/d.exec("abc").indices[2][0]`, 2},
		{"indices named", `/(?<x>b)/d.exec("abc").indices.groups.x[0]`, 1},
		{"indices unmatched undefined", `/(a)|(b)/d.exec("a").indices[2] === undefined ? 1 : 0`, 1},
		{"no indices without d", `/b/.exec("abc").indices === undefined ? 1 : 0`, 1},
		{"hasIndices getter", `/x/d.hasIndices ? 1 : 0`, 1},
		{"species is RegExp", `RegExp[Symbol.species] === RegExp ? 1 : 0`, 1},
		{"strict lastIndex throws", `var r = /a/g; Object.defineProperty(r, "lastIndex", { writable: false }); var o; try { r.exec("a"); o = 0 } catch (e) { o = e instanceof TypeError ? 1 : 0 } o`, 1},
		{"replace nonwritable lastIndex throws", `var r = /./g; Object.defineProperty(r, "lastIndex", { writable: false }); var o; try { r[Symbol.replace]("x", "y"); o = 0 } catch (e) { o = e instanceof TypeError ? 1 : 0 } o`, 1},
		{"u-mode empty advances by codepoint", `"\u{1F600}\u{1F600}".match(/(?:)/gu).length`, 3},
		{"empty match count bmp", `"ab".match(/(?:)/g).length`, 3},
	}
	runRegexpCases(t, cases)
}

// matchAll → RegExpStringIterator.
func TestRegExpMatchAll(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"matchAll count", `[..."a1b2c3".matchAll(/\d/g)].length`, 3},
		{"matchAll capture", `[..."test1test2".matchAll(/test(\d)/g)][1][1] === "2" ? 1 : 0`, 1},
		{"matchAll index", `"a1b2".matchAll(/\d/g).next().value.index`, 1},
		{"matchAll named group", `"2020-01".matchAll(/(?<y>\d+)/g).next().value.groups.y === "2020" ? 1 : 0`, 1},
		{"matchAll for-of", `var n = 0; for (var m of "a1b2".matchAll(/\d/g)) n++; n`, 2},
		{"matchAll self iterator", `var it = "abc".matchAll(/./g); it[Symbol.iterator]() === it ? 1 : 0`, 1},
		{"matchAll done", `var it = "a".matchAll(/a/g); it.next(); it.next().done ? 1 : 0`, 1},
		{"matchAll toStringTag", `"x".matchAll(/x/g)[Symbol.toStringTag] === "RegExp String Iterator" ? 1 : 0`, 1},
		{"matchAll string arg global", `[..."a1a1".matchAll("a")].length`, 2},
		{"matchAll non-global throws", `var r; try { "a".matchAll(/x/); r = 0 } catch (e) { r = e instanceof TypeError ? 1 : 0 } r`, 1},
		{"matchAll empty global terminates", `[..."ab".matchAll(/(?:)/g)].length`, 3},
	}
	runRegexpCases(t, cases)
}

// Regression cases for three test262-driven fixes: named and unnamed groups numbered strictly left to
// right (noteCaptureNameE/assignNameSlotsE in internal/regexp2/syntax/parser.go); `.` excluding all four
// LineTerminators (ECMAAnyClass in internal/regexp2/syntax/charclass.go); and a same-alternative
// duplicate named group being a SyntaxError (validateDuplicateGroupNames in internal/js/runtime/regexp.go).
func TestRegExpRegressionFixes(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"named group before unnamed group numbered first", `"bab".match(/.(?<a>a)(.)/)[1] === "a" ? 1 : 0`, 1},
		{"unnamed group after named group numbered second", `"bab".match(/.(?<a>a)(.)/)[2] === "b" ? 1 : 0`, 1},
		{"dot excludes LS/PS like it excludes LF/CR", `/^.$/.test("\u2028") || /^.$/.test("\u2029") ? 1 : 0`, 0},
		{"dot still matches an ordinary BMP char", `/^.$/.test("a") ? 1 : 0`, 1},
		{"same-alternative duplicate name is a SyntaxError", `var r; try { new RegExp("(?<x>a)(?<x>b)"); r = 0 } catch (e) { r = e instanceof SyntaxError ? 1 : 0 } r`, 1},
		{"mutually-exclusive duplicate name still compiles", `var s = "(?<x>a)|(?<x>b)"; new RegExp(s).source === s ? 1 : 0`, 1},
	}
	runRegexpCases(t, cases)
}

// TestRegExpCrossRealmAccessors: a built-in [[Call]] must run under the CALLEE's own [[Realm]] (spec
// 10.3.1, calleeRealmSwitch in internal/js/runtime/realm.go), so RegExp's flag/source getters obtained from
// another realm (via $262.createRealm()) compare `this` against, and throw a TypeError from, their own realm.
func TestRegExpCrossRealmAccessors(t *testing.T) {
	m := mem.New(1<<20, 1<<16)
	v := New(m)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	otherGlobal, err := v.CreateRealm()
	if err != nil {
		t.Fatalf("CreateRealm: %v", err)
	}
	otherGetter, err := v.EvalInRealm(otherGlobal.Ref(), "Object.getOwnPropertyDescriptor(RegExp.prototype, 'dotAll').get")
	if err != nil {
		t.Fatalf("EvalInRealm getter: %v", err)
	}
	if !otherGetter.IsFunction() {
		t.Fatalf("other realm's dotAll getter is not a function: %v", otherGetter)
	}
	otherTypeErrorProto, err := v.EvalInRealm(otherGlobal.Ref(), "TypeError.prototype")
	if err != nil {
		t.Fatalf("EvalInRealm TypeError.prototype: %v", err)
	}
	primaryProto, err := v.EvalScript("RegExp.prototype")
	if err != nil {
		t.Fatalf("EvalScript RegExp.prototype: %v", err)
	}

	// Call the OTHER realm's getter with `this` = the PRIMARY realm's RegExp.prototype. Primary's
	// proto has no [[OriginalFlags]] slot and is not SameValue as the OTHER realm's own
	// %RegExp.prototype%, so this must throw — and the thrown TypeError must be built from the OTHER
	// (callee) realm, not the primary (caller) realm.
	_, cerr := v.Call(otherGetter, primaryProto, nil)
	te, ok := cerr.(*ThrownError)
	if !ok {
		t.Fatalf("expected a *ThrownError (cross-realm getter must throw), got: %v", cerr)
	}
	if !te.Value.IsObjectLike() {
		t.Fatalf("thrown value is not an object: %v", te.Value)
	}
	if gotProto := v.readU32(te.Value.Ref(), value.ObjProtoOff); gotProto != otherTypeErrorProto.Ref() {
		t.Errorf("thrown error's [[Prototype]] = %d, want the OTHER realm's TypeError.prototype (%d) — got the wrong realm's error", gotProto, otherTypeErrorProto.Ref())
	}
}

func runRegexpCases(t *testing.T, cases []struct {
	name, src string
	want      float64
}) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			if !got.IsNumber() || got.Number() != tc.want {
				t.Errorf("%q = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}
