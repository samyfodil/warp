package js

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestFunctionSource(t *testing.T) {
	r := newRT(t)
	src := `const s = 'é😀';
function decl(a, b) { return a + b; }
const expr = function named() {};
const arrow = (x) => x;
const bare = y => y;
const asyncBare = async z => z;
const o = { m() {}, get g() { return 1; }, ['k' + 1]() {}, async *gen() {}, 'q r'() {} };
class C { static s() {} #p() {} meth(/* ( */ v) {} }
class D { x = 1; constructor(w) {} }
const bound = decl.bind(null, 1);
const nested = function outer() { return function () {}; }();
const renamed = () => {};
Object.defineProperty(renamed, 'name', { value: 'other' });
const hidden = function shown() {};
Object.defineProperty(hidden, 'name', { get() { throw 1; } });
[decl, expr, arrow, bare, asyncBare, o.m, Object.getOwnPropertyDescriptor(o, 'g').get, o.k1, o.gen, o['q r'],
	C.s, C.prototype.meth, bound, nested, C, D, renamed, hidden, Math.max, 1];`
	all := must(t)(r.RunScript("funcs.js", src))
	want := []struct {
		name, at string
		ok       bool
	}{
		{"decl", "(a, b) {", true},
		{"named", "() {};\nconst arrow", true},
		{"arrow", "(x) => x", true},
		{"bare", "y => y", true},
		{"asyncBare", "async z => z", true}, // V8 starts an async arrow at its async
		{"m", "() {}, get", true},
		{"get g", "() { return 1", true},
		{"k1", "() {}, async", true},
		{"gen", "() {}, 'q r'", true},
		{"q r", "() {} };", true},
		{"s", "() {} #p", true},
		{"meth", "(/* ( */ v)", true},
		{"decl", "(a, b) {", true},
		{"", "() {}; }();", true},
		{"C", "class C {", true},
		{"D", "(w) {} }", true},
		{"other", "() => {};\nObject", true},
		{"shown", "() {};\nObject.defineProperty(hidden", true},
		{"", "", false},
		{"", "", false},
	}
	for i, w := range want {
		fn := must(t)(all.GetIndex(int64(i)))
		got, ok := r.FunctionSource(fn)
		if ok != w.ok {
			t.Fatalf("%d: ok %v, want %v", i, ok, w.ok)
		}
		if !ok {
			continue
		}
		at := strings.Index(src, w.at)
		if at < 0 {
			t.Fatalf("%d: %q not in the source", i, w.at)
		}
		if pos := len(utf16.Encode([]rune(src[:at]))); got != (FunctionSource{Script: "funcs.js", Name: w.name, Position: pos}) {
			t.Errorf("%d: %+v, want %s at %d", i, got, w.name, pos)
		}
	}
}
