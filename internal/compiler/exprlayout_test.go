package compiler

import (
	"fmt"
	"sort"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser"
)

// TestCompileExprLayout guards compileExpr's register-layout contract: a compiled expression consumes
// exactly one temp slot -- its value lands in the register that was the temp cursor on entry, and the
// cursor ends one above it.
//
// Every consecutive-register window builder (OpCall / OpConstruct / OpSuperCall arguments, array-literal
// elements, OpConcatTemplate substitutions) compiles its children in a loop and names the window by its
// base register, discarding what each compileExpr returned. A child landing a slot high shifts the whole
// window: the op reads that child's scratch instead of its result and drops the last element.
// The cases cover every shape that returns through a non-trivial register dance, plus the windows.
func TestCompileExprLayout(t *testing.T) {
	type viol struct {
		kind                  string
		resultDelta, topDelta int
	}
	seen := map[viol]string{}
	exprLayoutCheck = func(e ast.Expr, entryTop, result, exitTop uint16) {
		if result == entryTop && exitTop == entryTop+1 {
			return
		}
		v := viol{fmt.Sprintf("%T", e), int(result) - int(entryTop), int(exitTop) - int(entryTop)}
		if _, dup := seen[v]; !dup {
			seen[v] = ""
		}
	}
	defer func() { exprLayoutCheck = nil }()

	srcs := []string{
		"function A(n){ var f = o => o + 1; return f(n); } A(1);",
		"function A(n){ var f = o => o + 1; return `${f(n)}${\"D\"}${f(n)}`; } A(1);",
		"function A(n){ var f = o => o + 1; function h(a,b){return a+b;} return h(f(n), 5); } A(1);",
		"function A(n){ var f = o => o + 1; function C(a,b){this.v=a+b;} return new C(f(n), 5); } A(1);",
		"function A(n){ var f = o => o + 1; return [f(n), 5, f(n)]; } A(1);",
		"function A(n){ var f = (a,b,c) => a+b+c; return f(n,1,2); } A(1);",
		"function A(n){ var f = o => { var t = o + 1; var u = t * 2; return u; }; return [f(n), f(n)]; } A(1);",
		"function A(n){ var f = o => o + 1; var g = a => a * 2; return g(f(n)); } A(1);",
		"function A(n){ return [(function(t){ return t+1; })(n), 2]; } A(1);",
		"class B { constructor(a,b){this.v=a+b;} } class D extends B { constructor(n){ var f=o=>o+1; super(f(n), 5); } } new D(1);",
		"class C { #x = 0; m(){ return [this.#x = 7, 1]; } } new C().m();",
		"class C { #x = 0; m(){ return `${this.#x = 7}${\"D\"}`; } } new C().m();",
		"class C { #x = 1; m(){ return [this.#x += 6, this.#x ||= 2, this.#x &&= 3, this.#x ??= 4]; } } new C().m();",
		"class C { get #g(){return 1;} set #g(v){} m(){ return [this.#g = 7, 1]; } } new C().m();",
		"var o = { m(){ return [delete super.q, 1]; } }; o.m();",
		"var o = { m(k){ return [delete super[k], 1]; } }; o.m(0);",
		"var a = [1,2,3]; var o = {x:1, ['k'+1]: 2, ...a}; var s = `${a[0]}${o.x}`; s;",
		"function f(a, b = 1, ...r){ return [a, b, r, arguments.length, ...r]; } f(1,2,3);",
		"var x = 1; x++; ++x; x--; --x; x += 2; x **= 2; x ||= 3; x &&= 4; x ??= 5; x;",
		"var o = {p:1}; o.p++; o.p += 2; o.p ||= 3; o?.p; o?.[0]; o?.q?.(); (o.p, o.p);",
		"var a = [1]; a[0]++; a[0] += 1; a[0] ||= 2; a[0] ??= 3; a.length;",
		"typeof x === 'number'; typeof x; void 0; !x; -x; +x; ~x; x in {}; x instanceof Object;",
		"var y = 1 ? 2 : 3; var z = (1 && 2 || 3) ?? 4; var w = (1, 2, 3); [y,z,w];",
		"var s = 'ab'; s.length; (s + s).length; `x${s}y`.length; String(s).length; s.charCodeAt(0);",
		"function* g(){ var q = yield 1; var r = yield* [2]; return [q, r]; } g().next();",
		"async function h(){ var v = await 1; return [v, await 2]; } h();",
		"function f(){ return [new.target, this]; } new f();",
		"class K { static s = 1; #p = 2; static { K.t = 3; } m(){ return [#p in this, this.#p]; } } new K().m();",
		"class L extends Object { constructor(){ super(); this.v = super.toString(); super.x = 1; super.x += 1; super.x++; } } new L();",
		"var [p, q = 1, ...rest] = [1,2,3]; var {u, v: vv = 2, ...others} = {u:1}; [p,q,rest,u,vv,others];",
		"label: for (var i of [1,2]) { for (var k in {a:1}) { if (k) continue label; } } try { throw 1; } catch (e) { e; } finally { 0; }",
		"var re = /a/g; re.test('a'); 'a'.replace(re, m => m); [1,2].map(v => v * 2).filter(v => v > 1);",
		"var f2 = function nm(n){ return n <= 1 ? 1 : nm(n-1); }; f2(3); (() => 1)(); (function(){ return 1; })();",
		"var t = tag`a${1}b`; function tag(s, ...v){ return [s, v]; } t;",
		"var big = 1n + 2n; var sym = Symbol('s'); var m = new Map([[1,2]]); [big, sym, m.get(1)];",
		"with ({a: 1}) { a; a = 2; a++; } var e2 = eval('1'); [e2];",
		"var d = 1; { let d2 = 2; const d3 = 3; d = d2 + d3; } d;",
		"import('x');",
	}
	for _, src := range srcs {
		prog, err := parser.Parse("layout.js", src)
		if err != nil {
			t.Fatalf("parse(%q): %v", src, err)
		}
		func() {
			// A source the compiler legitimately refuses (module-only syntax in a script, say) still
			// exercised every expression it DID reach before bailing — the recorded violations stand.
			defer func() { recover() }()
			Compile(prog)
		}()
	}
	if len(seen) == 0 {
		return
	}
	keys := make([]string, 0, len(seen))
	for v := range seen {
		keys = append(keys, fmt.Sprintf("%s: result landed %d slot(s) above the entry cursor, top moved by %d",
			v.kind, v.resultDelta, v.topDelta))
	}
	sort.Strings(keys)
	t.Fatalf("compileExpr's register-layout contract is broken — a consecutive-register window (call/new/super"+
		" args, array elements, template substitutions) built over any of these reads the WRONG registers:\n  %v", keys)
}
