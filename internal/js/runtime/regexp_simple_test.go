package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/regexp2"
)

// TestRegExpSimpleMatchesEngine checks the byte-scan form of every pattern that has one against the
// matcher itself: the same leftmost match from every start in every subject.
func TestRegExpSimpleMatchesEngine(t *testing.T) {
	simple := []struct{ src, flags string }{
		{`\/$`, ""}, {`\\`, "g"}, {`%5F`, "g"}, {`^\[project\]\/`, ""}, {`\/route$`, ""}, {`^\/+`, ""},
		{`["'&<>]`, ""}, {`[^\t\x20-\x7e\x80-\xff]`, ""}, {"^[\\^_`a-zA-Z\\-0-9!#$%&'*+.|~]+$", ""},
		{`a*`, "g"}, {`x*$`, ""}, {`^a{2,3}`, ""}, {`[a-c]{2,3}$`, ""}, {`\d+`, "g"}, {`\s+`, "g"},
		{`[^/]+$`, ""}, {`.`, "s"}, {`^.+$`, "u"}, {`abc`, "u"}, {`\w{2}`, "g"}, {`^abc$`, ""},
		{`(?:ab)c`, ""}, {`b{2,}`, ""}, {`[^a]*`, "v"}, {`^$x`, ""}, {`a|b`, ""}, {`a$`, "y"}, {`.`, ""}, {`\/`, "d"},
	}
	subjects := []string{"", "a", "/", "ab/", "/srv/app/page", "aaab", "xx", "abcabc", "a\\b\\c",
		"%5F%5f_%5F", "[project]/x", "x/route", "///a//", "say \"hi\" & <b>", "\t\x7f\x01 ok", "abc", "bbb b",
		"12 345  6", "tok-en_1", "tok en", "a\nb", "zzx", "cccab", "x$x", "ab\r\n"}
	for _, c := range simple {
		bits, err := parseRegExpFlags(c.flags)
		if err != nil {
			t.Fatal(err)
		}
		prog, err := compileRegex(c.src, bits)
		if err != nil {
			t.Fatalf("/%s/%s: %v", c.src, c.flags, err)
		}
		sp := prog.Simple()
		if sp == nil {
			if c.src == `^$x` {
				continue
			}
			t.Errorf("/%s/%s: no byte-scan form", c.src, c.flags)
			continue
		}
		for _, s := range subjects {
			subj := regexp2.Subject{Runes: []rune(s), ASCII: s, IsASCII: true}
			for from := 0; from <= len(s); from++ {
				st, en, err := sp.Find(s, from, nil)
				if err != nil {
					t.Fatal(err)
				}
				m, err := prog.FindSubject(&subj, from, false)
				if err != nil {
					t.Fatal(err)
				}
				wst, wen := -1, -1
				if m != nil {
					wst, wen = m.Index, m.Index+m.Length
				}
				if st != wst || (st >= 0 && en != wen) {
					t.Errorf("/%s/%s on %q from %d: [%d,%d), matcher [%d,%d)", c.src, c.flags, s, from, st, en, wst, wen)
				}
			}
		}
	}
	for _, c := range []struct{ src, flags string }{
		{`(a)`, ""}, {`a`, "i"}, {`^a`, "m"}, {`a$`, "m"}, {`a+?`, ""}, {`\bfoo`, ""}, {`é`, ""},
		{`a[b]`, ""}, {`^$`, ""}, {`a{0}`, ""}, {`(?<n>a)`, ""}, {`[a-z]+@`, ""},
	} {
		bits, _ := parseRegExpFlags(c.flags)
		prog, err := compileRegex(c.src, bits)
		if err != nil {
			t.Fatalf("/%s/%s: %v", c.src, c.flags, err)
		}
		if sp := prog.Simple(); sp != nil && c.src != `a[b]` {
			t.Errorf("/%s/%s: unexpected byte-scan form %+v", c.src, c.flags, *sp)
		}
	}
}

// TestRegExpSimplePaths runs test, exec and replace through the byte-scan paths and through the
// refusals around them (non-ASCII subjects and replacements, `$` templates, sticky and global
// lastIndex, a lastIndex object, an own or patched exec, a flags getter, cons strings). The want is
// what node v26.0.0 prints.
func TestRegExpSimplePaths(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"simple", `(function () {
var out = [];
out.push("/a/b/".replace(/\/$/, ""), "/a/b".replace(/\/$/, ""), "a\\b\\c".replace(/\\/g, "/"), "x%5Fy%5F".replace(/%5F/g, "_"));
out.push("[project]/app".replace(/^\[project\]\//, ""), "///a".replace(/^\/+/, ""), "ab".replace(/x*/g, "-"), "aaa".replace(/a/g, ""));
out.push("é/".replace(/\/$/, ""), "a/".replace(/\/$/, "$&$&"), "a/b/".replace(/\//g, "é"), "ab".replace(/b/, "😀"));
var g = /b/g; g.lastIndex = 5; out.push("abcb".replace(g, "X"), g.lastIndex);
var y = /b/y; y.lastIndex = 1; out.push("abcb".replace(y, "X"), y.lastIndex);
var n = /b/; n.lastIndex = 7; out.push("abcb".replace(n, "X"), n.lastIndex);
var html = /["'&<>]/;
out.push(html.exec("plain text"), html.exec("a & b")[0], html.exec("a & b").index, html.exec("é<").index, html.lastIndex);
var tok = /^[\^_` + "`" + `a-zA-Z\-0-9!#$%&'*+.|~]+$/;
out.push(tok.test("content-type"), tok.test("bad header"), tok.test(""), tok.test("é"));
var li = /a/; li.lastIndex = {valueOf: function () { out.push("valueOf"); return 0; }}; out.push(li.test("a"), li.exec("b"));
var own = /a/; own.exec = function () { out.push("own exec"); return null; }; out.push(own.test("a"));
var cons = "ab"; for (var i = 0; i < 3; i++) cons += "/"; out.push(cons.replace(/\/$/, ""), /\/$/.test(cons));
var gl = /\//g; gl.lastIndex = 3; out.push(gl.test("a/b"), gl.lastIndex);
var sub = "x/"; out.push(sub.replace(/\/$/, "") === "x", "x".replace(/\/$/, "") === "x");
Object.defineProperty(RegExp.prototype, "flags", {get: function () { out.push("flags getter"); return ""; }, configurable: true});
out.push("a/b/".replace(/\//g, "-"));
delete RegExp.prototype.flags;
var saved = RegExp.prototype.exec; RegExp.prototype.exec = function (s) { out.push("proto exec"); return saved.call(this, s); };
out.push(/b/.test("abc"), "abc".replace(/b/, "B"));
RegExp.prototype.exec = saved;
return JSON.stringify(out);
})()`,
		`["/a/b","/a/b","a/b/c","x_y_","app","a","-a-b-","","é","a//","aébé","a😀","aXcX",0,"aXcb",2,"aXcb",7,null,"&",2,1,0,true,false,false,false,"valueOf","valueOf",true,null,"own exec",false,"ab//",true,false,0,true,true,"flags getter","a-b/","proto exec","proto exec",true,"aBc"]`}})
}

// TestRegExpASCIIPaths runs programs with no byte-scan form (captures, named groups, lookaround, the
// i and u flags, alternations, lazy and empty matches, backtracking) through test, exec (a miss, and
// a match's result array: its keys, index, input and groups) and a $-free replace over all-ASCII
// subjects, next to non-ASCII ones, the d flag, a lastIndex object, a $ template and a long global
// replace. The want is what node v26.0.0 prints.
func TestRegExpASCIIPaths(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"ascii", `(function () {
var out = [];
out.push("/_next/static/app/page.js".replace(/\.[^.]+$/, ""), "a.b.c".replace(/\.[^.]+$/, ""), "noext".replace(/\.[^.]+$/, ""));
out.push("x/node_modules/next/dist/client/components/builtin/a.js".replace(/^(.*[\\/])?next[\\/]dist[\\/]client[\\/]components[\\/]builtin[\\/]/, ""));
out.push("2024-01-02".replace(/(\d+)-(\d+)/g, "X"), "aBcAbC".replace(/b/gi, "-"), "abcabc".replace(/(?<=a)b/g, "_"), "ab".replace(/(?:)/g, "."));
out.push("abc".replace(/(?<n>b)/, "[n]"), "hello world".replace(/\bw/, "W"), "a1b22c333".replace(/\d+/g, "#"), "aaa".replace(/a*?/g, "-"));
out.push("ab".replace(/\p{L}/gu, "L"), "aéb".replace(/\p{L}/gu, "L"), "x-y".replace(/(-)|(z)/g, "+"));
out.push(/^\/index(\/|$)/.test("/index"), /^\/index(\/|$)/.test("/index/x"), /^\/index(\/|$)/.test("/indexer"));
out.push(/Googlebot(?!-)|Googlebot$/i.test("Mozilla googlebot/2.1"), /Googlebot(?!-)|Googlebot$/i.test("Googlebot-Image"), /\/\[[^/]+\](?=\/|$)/.test("/blog/[slug]"));
out.push(/(a)|b/.exec("xyz"), /(a)|b/.exec("xbz")[0], /(a)|b/.exec("xbz")[1], /(?<k>q)/.exec("qq").groups.k);
var g = /o/g; g.lastIndex = 2; out.push(g.test("foo"), g.lastIndex, "foo".replace(/(o)/g, "0"));
var nl = /(x)/; nl.lastIndex = {valueOf: function () { out.push("vo"); return 0; }}; out.push("axb".replace(nl, "Y"), nl.exec("q"));
var bt = /(a+)+b/; out.push(bt.test("aaaaaaaaaaaaaaaab"));
out.push("é".replace(/(é)/, "e"), /(é)/.test("café"), "Ab".replace(/[a-z]/i, "?"));
out.push("a,b;c".split(/[,;]/).join("|"), "aXbXc".replace(/(X)/g, "$1$1"));
var lng = "ab".repeat(5000); out.push(lng.replace(/(b)/g, "").length, /(z)/.test(lng));
var ex = /c(d)?/.exec("abcx"); out.push(JSON.stringify(ex), Object.keys(ex).join(), ex.input, ex.index, ex.groups, ex.length, Array.isArray(ex));
out.push(/x/d.exec("ax").indices[0].join(), /["'&<>]/.exec("a 'q' b").index, /(?:a|b)+/.exec("xxabab")[0]);
return JSON.stringify(out);
})()`,
		`["/_next/static/app/page","a.b","noext","a.js","X-02","a-cA-C","a_ca_c",".a.b.","a[n]c","hello World","a#b#c#","-a-a-a-","LL","LLL","x+y",true,true,false,true,false,true,null,"b",null,"q",true,3,"f00","vo","vo","aYb",null,true,"e",true,"?b","a|b|c","aXXbXXc",5000,false,"[\"c\",null]","0,1,index,input,groups","abcx",2,null,2,true,"1,2",2,"abab"]`}})
}
