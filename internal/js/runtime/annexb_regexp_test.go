package runtime

import "testing"

// RegExp.prototype.compile replaces a RegExp's pattern and flags in place, as V8 does for any RegExp
// receiver; each row is node 23.11's answer.
func TestRegExpCompile(t *testing.T) {
	cases := []struct{ src, want string }{
		{`const r = /a/g; r.lastIndex = 3; [r.compile("b", "i") === r, r.source, r.flags, r.lastIndex].join()`, "true,b,i,0"},
		{`class R extends RegExp {} const r = new R("a"); r.compile("c"); r.source`, "c"},
		{`String(/a/.compile()) + String(/a/.compile(undefined, "g")) + String(/a/.compile(null))`, "/(?:)//(?:)/g/null/"},
		{`const s = /s/y; String(s.compile(s))`, "/s/y"},
		{`try { /a/.compile(/b/, "g") } catch (e) { e.constructor.name + ": " + e.message }`, "TypeError: Cannot supply flags when constructing one RegExp from another"},
		{`try { RegExp.prototype.compile.call({}, "a") } catch (e) { e.message }`, "Method RegExp.prototype.compile called on incompatible receiver #<Object>"},
		{`const f = /a/; Object.defineProperty(f, "lastIndex", { writable: false }); try { f.compile("c") } catch (e) { e.message + " " + f.source }`, "Cannot assign to read only property 'lastIndex' of object '[object RegExp]' c"},
		{`const lit = () => /q/g; const a = lit(); a.compile("w"); String(lit()) + String(a)`, "/q/g/w/"},
		{`const t = /x(\d)/; t.compile("y(\\w)"); [t.test("yz"), "yk".replace(t, "[$1]")].join()`, "true,[k]"},
		{`try { /a/.compile("a", "gg") } catch (e) { e.constructor.name }`, "SyntaxError"},
		{`[RegExp.prototype.compile.length, RegExp.prototype.compile.name].join()`, "2,compile"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			got, _ := runStackProg(t, c.src, tr.opts...)
			if got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, c.want)
			}
		}
	}
}
