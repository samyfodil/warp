//go:build arm64 || amd64

package runtime

import "testing"

// TestRegExpScanKernels runs RegExp.prototype.test and String.prototype.replace and replaceAll over
// regexps whose patterns have a byte-scan form (jitcore's RegExpTest and the replace kernels'
// regExpReplace), next to the ones the kernels leave to Go: patterns with none, non-ASCII subjects, $
// templates, replacer functions, own properties, sticky and frozen regexps, a String lastIndex, a
// subclass, and a patched exec. Both tiers run under GC stress, the legacy RegExp properties read
// what the kernels noted, and a native run with no stress counts the times Go's pristine check ran:
// for a pattern's first call, which makes its byte-scan program, once for a test and twice for a
// replace (its @@replace lookup and the builtin), and none after. The want is what node v23.11.1
// prints.
func TestRegExpScanKernels(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		decisions       int // -1: not counted
	}{
		{"test", `function f(s) { return /^[\w-]+$/.test(s) + /\/$/.test(s) + /ab/.test(s); } var r = 0;
			for (var i = 0; i < 300; i++) r += f("tok-" + i) + f("a/b" + i + "/") + f("xab" + i); r`, "1200", 3},
		{"replace", `function f(s) { return s.replace(/\/$/, "") + s.replace(/\//g, "-") + s.replace(/^\/+/, "") + s.replace(/[aeiou]{2,}/g, "#") + s.replaceAll(/o/g, "0"); } var r = [];
			for (var i = 0; i < 300; i++) r.push(f("//foo/boo" + i + "/")); r.slice(295).join()`,
			"//foo/boo295--foo-boo295-foo/boo295///f#/b#295///f00/b00295/,//foo/boo296--foo-boo296-foo/boo296///f#/b#296///f00/b00296/," +
				"//foo/boo297--foo-boo297-foo/boo297///f#/b#297///f00/b00297/,//foo/boo298--foo-boo298-foo/boo298///f#/b#298///f00/b00298/," +
				"//foo/boo299--foo-boo299-foo/boo299///f#/b#299///f00/b00299/", 10},
		{"empty matches", `function f(s) { return s.replace(/x*/g, "-") + s.replace(/\d*$/, "!"); } var r = [];
			for (var i = 0; i < 300; i++) r.push(f("ab" + i)); r.slice(298).join()`, "-a-b-2-9-8-ab!,-a-b-2-9-9-ab!", 4},
		{"no scan form", `function f(s) { return s.replace(/^/, ">") + s.replace(/$/g, "<"); } var r = [];
			for (var i = 0; i < 300; i++) r.push(f("ab" + i)); r.slice(298).join()`, ">ab298ab298<,>ab299ab299<", -1},
		{"lastIndex", `var g = /b/g, n = /b/, r = []; function f(s) { g.lastIndex = 5; n.lastIndex = 7; return s.replace(g, "X") + g.lastIndex + s.replace(n, "Y") + n.lastIndex + n.test(s) + n.lastIndex; }
			for (var i = 0; i < 300; i++) r.push(f("abcb" + i)); r.slice(298).join()`, "aXcX2980aYcb2987true7,aXcX2990aYcb2997true7", 4},
		{"legacy", `function f(s) { var t = /o+/.test(s); var a = RegExp.lastMatch + RegExp.leftContext + "|" + RegExp.rightContext + RegExp.input; var u = s.replace(/[a-z]+/g, "W"); return t + a + "|" + RegExp.lastMatch + RegExp.leftContext + "|" + RegExp["$'"] + RegExp.input + u; }
			var r = [], junk; for (var i = 0; i < 300; i++) { r.push(f("12foo" + i + "bar")); junk = []; for (var j = 0; j < 20; j++) junk.push({j: "x" + j}); } r.slice(298).join()`,
			"trueoo12f|298bar12foo298bar|bar12foo298|12foo298bar12W298W,trueoo12f|299bar12foo299bar|bar12foo299|12foo299bar12W299W", 3},
		{"input", `var r = []; for (var i = 0; i < 300; i++) { /b/.test("ab" + i); RegExp.input = "set" + i; r.push(RegExp.input + RegExp.lastMatch + /c/.test("xc") + RegExp.input); } r.slice(298).join()`,
			"set298btruexc,set299btruexc", 2},
		{"refusals", `var r = []; for (var i = 0; i < 300; i++) {
			var o = /b/; o.k = 1; var y = /b/y; var li = /b/; li.lastIndex = "1";
			r.push("abc".replace(o, "X"), "abc".replace(y, "Y"), y.lastIndex, li.test("ab"), "é/b".replace(/b/, "B"), "a/b".replace(/\//, "$&$&"), "ab".replace(/b/, function (m) { return m + i; }));
			if (i == 150) { var ex = RegExp.prototype.exec; RegExp.prototype.exec = function (s) { r.push("ex"); return ex.call(this, s); }; }
			if (i == 152) RegExp.prototype.exec = ex;
			} r.slice(1040, 1060).join() + "|" + r.slice(-7).join()`,
			"é/B,a//b,ab148,aXc,abc,0,true,é/B,a//b,ab149,aXc,abc,0,true,é/B,a//b,ab150,ex,ex,ex|aXc,abc,0,true,é/B,a//b,ab299", -1},
		{"frozen", `var r = []; for (var i = 0; i < 300; i++) { var g = Object.freeze(/b/g); try { r.push("abc".replace(g, "X")); } catch (e) { r.push(e.name); }
			try { r.push("abc".replaceAll(/b/, "X")); } catch (e) { r.push(e.name); } } r.slice(-2).join()`, "TypeError,TypeError", -1},
		{"subclass", `class R extends RegExp {} var r = []; for (var i = 0; i < 300; i++) { var x = new R("b", "g"); r.push("abcb".replace(x, "Z"), x.test("bb"), new RegExp("[0-9]+", "g")[Symbol.replace]("a1b22", "#")); } r.slice(-3).join()`,
			"aZcZ,true,a#b#", -1},
		{"long", `var s = "ab/".repeat(2000), r = 0; for (var i = 0; i < 300; i++) { r += s.replace(/\//g, "").length + s.replace(/b\/a/g, "-").length + (/ab\/ab/.test(s) ? 1 : 0); } r`,
			"1800900", 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			for _, native := range []bool{false, true} {
				if got := runStressed(t, p, native); got != c.want {
					t.Fatalf("native %v: %q, want %q", native, got, c.want)
				}
			}
			n := 0
			ZZRegExpFastHook = func(uint32, bool) { n++ }
			got := runGetPropProgram(t, p, true)
			ZZRegExpFastHook = nil
			if got != c.want {
				t.Fatalf("native %q unstressed, want %q", got, c.want)
			}
			if c.decisions >= 0 && n > c.decisions && boundsHold() {
				t.Fatalf("%d calls reached Go's pristine check, want at most %d", n, c.decisions)
			}
		})
	}
}
