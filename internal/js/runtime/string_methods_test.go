package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Smoke test for the String.prototype method tail + String statics. Each case evaluates to a number
// (booleans encoded as 1/0) so it can reuse the numeric-result harness.
func TestStringMethodTail(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"codePointAt astral", `"a\u{1F600}".codePointAt(1)`, 128512},
		{"at negative", `"abc".at(-1) === "c" ? 1 : 0`, 1},
		{"lastIndexOf", `"abcabc".lastIndexOf("bc")`, 4},
		{"lastIndexOf miss", `"abc".lastIndexOf("z")`, -1},
		{"includes", `"hello".includes("ell") ? 1 : 0`, 1},
		{"startsWith pos", `"hello".startsWith("llo", 2) ? 1 : 0`, 1},
		{"endsWith", `"hello".endsWith("lo") ? 1 : 0`, 1},
		{"endsWith endPos", `"hello".endsWith("hell", 4) ? 1 : 0`, 1},
		{"substring swap", `"hello".substring(3, 1) === "el" ? 1 : 0`, 1},
		{"substr negative", `"hello".substr(-3, 2) === "ll" ? 1 : 0`, 1},
		{"concat", `"a".concat("b", "c") === "abc" ? 1 : 0`, 1},
		{"repeat", `"ab".repeat(3) === "ababab" ? 1 : 0`, 1},
		{"repeat zero", `"ab".repeat(0) === "" ? 1 : 0`, 1},
		{"repeat range error", `var r; try { "x".repeat(-1); r = 0 } catch (e) { r = e instanceof RangeError ? 1 : 0 } r`, 1},
		{"padStart", `"5".padStart(3, "0") === "005" ? 1 : 0`, 1},
		{"padEnd multichar fill", `"5".padEnd(4, "ab") === "5aba" ? 1 : 0`, 1},
		{"padStart no-op", `"hello".padStart(3) === "hello" ? 1 : 0`, 1},
		{"trim", `"  hi  ".trim() === "hi" ? 1 : 0`, 1},
		{"trimStart", `"\t hi".trimStart() === "hi" ? 1 : 0`, 1},
		{"trimEnd", `"hi \n".trimEnd() === "hi" ? 1 : 0`, 1},
		{"split basic", `"a,b,c".split(",").length`, 3},
		{"split chars", `"abc".split("").length`, 3},
		{"split no arg", `"abc".split().length`, 1},
		{"split limit", `"a,b,c".split(",", 2).length`, 2},
		{"split empty string sep", `"".split(",").length`, 1},
		{"split empty both", `"".split("").length`, 0},
		{"split keeps tail", `"a,b,".split(",")[2] === "" ? 1 : 0`, 1},
		{"replace first only", `"aaa".replace("a", "b") === "baa" ? 1 : 0`, 1},
		{"replace dollar-amp", `"abc".replace("b", "[$&]") === "a[b]c" ? 1 : 0`, 1},
		{"replace dollar-dollar", `"x".replace("x", "$$") === "$" ? 1 : 0`, 1},
		{"replace prefix suffix", "\"a-b-c\".replace(\"-\", \"$`|$'\") === \"aa|b-cb-c\" ? 1 : 0", 1},
		{"replace function", `"abc".replace("b", function (m, i) { return m.toUpperCase() + i; }) === "aB1c" ? 1 : 0`, 1},
		{"replaceAll", `"a.b.c".replaceAll(".", "/") === "a/b/c" ? 1 : 0`, 1},
		{"replaceAll empty", `"abc".replaceAll("", "-") === "-a-b-c-" ? 1 : 0`, 1},
		{"localeCompare lt", `"a".localeCompare("b") < 0 ? 1 : 0`, 1},
		{"localeCompare eq", `"a".localeCompare("a")`, 0},
		{"normalize NFD", `"Å".normalize("NFD").length`, 2},
		{"normalize bad form", `var r; try { "x".normalize("BAD"); r = 0 } catch (e) { r = e instanceof RangeError ? 1 : 0 } r`, 1},
		{"toLocaleUpperCase", `"abc".toLocaleUpperCase() === "ABC" ? 1 : 0`, 1},
		{"fromCharCode", `String.fromCharCode(72, 105) === "Hi" ? 1 : 0`, 1},
		{"fromCodePoint astral", `String.fromCodePoint(0x1F600).length`, 2},
		{"fromCodePoint range error", `var r; try { String.fromCodePoint(-1); r = 0 } catch (e) { r = e instanceof RangeError ? 1 : 0 } r`, 1},
		{"raw object", `String.raw({ raw: ["a", "b", "c"] }, 1, 2) === "a1b2c" ? 1 : 0`, 1},
		{"raw tagged", "String.raw`x${1}y\\n` === \"x1y\\\\n\" ? 1 : 0", 1},
	}
	runStringCases(t, cases)
}

// String.prototype methods are generic: RequireObjectCoercible(this) + ToString(this). Only
// toString/valueOf require an actual String.
func TestStringMethodsGeneric(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"slice on number", `String.prototype.slice.call(12345, 1, 3) === "23" ? 1 : 0`, 1},
		{"charAt on object", `String.prototype.charAt.call({}, 0) === "[" ? 1 : 0`, 1},
		{"toUpperCase on bool", `String.prototype.toUpperCase.call(true) === "TRUE" ? 1 : 0`, 1},
		{"concat on number", `String.prototype.concat.call(1, 2, 3) === "123" ? 1 : 0`, 1},
		{"indexOf on number", `String.prototype.indexOf.call(10101, "1", 1)`, 2},
		{"includes on number", `String.prototype.includes.call(12345, "34") ? 1 : 0`, 1},
		{"split on number length", `String.prototype.split.call(123, "2").length`, 2},
		{"null receiver throws", `var r; try { String.prototype.trim.call(null); r = 0 } catch (e) { r = e instanceof TypeError ? 1 : 0 } r`, 1},
		{"undefined receiver throws", `var r; try { String.prototype.slice.call(undefined); r = 0 } catch (e) { r = e instanceof TypeError ? 1 : 0 } r`, 1},
		{"toString stays strict", `var r; try { String.prototype.toString.call(5); r = 0 } catch (e) { r = e instanceof TypeError ? 1 : 0 } r`, 1},
		{"receiver coerced before throw", `var log = ""; var o = { toString: function () { log += "this"; return "ab"; } }; String.prototype.indexOf.call(o, "b"); log === "this" ? 1 : 0`, 1},
	}
	runStringCases(t, cases)
}

func runStringCases(t *testing.T, cases []struct {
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
