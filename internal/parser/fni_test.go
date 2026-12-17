package parser

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
)

// fniCollector lists what InferNames makes of every function literal and class of a program of source
// text, in the order their sources start.
type fniCollector struct {
	text  string
	names Names
	out   []string
}

func (c *fniCollector) VisitString(string) {}

func (c *fniCollector) VisitNode(n any) {
	switch f := n.(type) {
	case *ast.FuncLit:
		c.out = append(c.out, c.show(f.Source))
	case *ast.ClassExpr:
		c.out = append(c.out, "class "+c.show(f.Source))
		for _, m := range f.Methods {
			if m.Computed {
				c.out = append(c.out, "method "+c.show(m.Source))
			}
		}
	}
	if w, ok := n.(interface{ WalkChildren(ast.Visitor) }); ok {
		w.WalkChildren(c)
	}
}

// show is the name of the function of source text src: "?" for one InferNames has no record of.
func (c *fniCollector) show(src string) string {
	n, ok := c.names.At(c.text, src)
	if !ok {
		return "?"
	}
	s := "-"
	if n.Set {
		s = fmt.Sprintf("%q", n.Name)
		if n.Lead != 0 {
			s += fmt.Sprintf(" lead %d", n.Lead)
		}
	}
	if n.Eager {
		s += " eager"
	}
	return s
}

// TestInferredNames: the names V8's FuncNameInferrer gives the unnamed functions of a parse, before
// the compiler puts an enclosing function's name in front (Inferred.Of), and which functions V8
// compiles eagerly. The end-to-end cases, checked against node, are nodejs/node's TestInferredNames.
//
// Ablate: drop the fniReset of an arrow without a parenthesis (arrow-param); skip empty names in
// fniFrame.name (the empty-* cases); drop the RemoveLast after a call's arguments (call-in-literal).
func TestInferredNames(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"member", `o.a.b = function () {};`, `"o.a.b"`},
		{"prototype", `F.prototype.m = function () {};`, `"F.m"`},
		{"chain", `o.x = o.y = function () {};`, `"o.x.o.y"`},
		{"var", `var v = [function () {}];`, `"v"`},
		{"var-var", `var v = w = [function () {}];`, `"w"`},
		{"literal", `o.p = { q: { r: [function () {}] } };`, `"o.p.q.r"`},
		{"computed", `o[k] = function () {};`, `"o.<computed>"`},
		{"index", `o['1'] = function () {};`, `"o.<computed>"`},
		{"string-key", `o['two words'] = function () {};`, `"o.two words"`},
		{"empty-key", `o[''] = function () {};`, `"o."`},
		{"empty-mid", `o[''].y = function () {};`, `"o..y"`},
		{"empty-first", `this[''] = function () {};`, `"" lead 1`},
		{"empty-then", `this[''].y = function () {};`, `"y" lead 1`},
		{"call-rhs", `o.c = f(function () {});`, `-`},
		{"call-in-literal", `o.l = { m: f(function () {}) };`, `-`},
		{"iife", `o.p = (function () { o.m = function () {}; })();`, `- eager|"o.p.o.m"`},
		{"bang", `!function () { o.k = function () {}; }();`, `- eager|"o.k"`},
		{"paren", `o.q = (function () {});`, `"o.q" eager`},
		{"arrow-iife", `o.s = (() => { o.j = function () {}; })();`, `- eager|"o.s.o.j"`},
		{"lazy-arrow", `o.g = () => { o.h = function () {}; };`, `"o.g"|"o.h"`},
		// An eager arrow's body is named in the parse around it, under the names of its head: V8 pushes
		// no name for a lone parameter, but keeps a rest parameter's.
		{"arrow-param", `o.m = (x => { this.n = [function () {}][0]; })();`, `- eager|"o.m.n"`},
		{"arrow-rest", `o.k = ((...r) => { this.l = [function () {}][0]; })();`, `- eager|"o.k.r.l"`},
		{"class", `o.C = class { m() { o.n = function () {}; } };`, `class "o.C"|"o.n"`},
		{"computed-method", `o.D = class { [k]() {} };`, `class "o.D"|method "o.D"`},
		{"field", `class F { x = [function () {}][0]; }`, `class -|"x"`},
		// V8 names a default while the target is still an object literal: the key goes first.
		{"destructure", `({ a: o.b = [function () {}][0] } = {});`, `"a.o.b"`},
		{"shorthand-default", `({ a = [function () {}][0] } = {});`, `"a.a"`},
		{"logical", `o.u = o.u || function () {};`, `"o.u"`},
		{"getter", `o.g = { get x() { return function () {}; } };`, `-|-`},
		// A function argument waits for a name until the call's end, so a later argument's object
		// literal names it after its first property (node's `onImport.tracePromise(async () => {}, {
		// __proto__: null, ... })`, "onImport.tracePromise.__proto__").
		{"arg-literal", `f(function () {}, { a: 1 });`, `"f.a"`},
		{"arg-proto", `o.t(() => {}, { __proto__: null, b: 1 });`, `"o.t.__proto__"`},
		{"arg-nested", `o.t(() => {}, { e: { f: 1 } });`, `"o.t.e.f"`},
		{"arg-array", `o.t(() => {}, 5, [{ d: 1 }]);`, `"o.t.d"`},
		{"arg-computed", `o.t(() => {}, { ["g"]: 1 });`, `"o.t"`},
		{"arg-spread", `o.t(() => {}, { ...{}, i: 1 });`, `"o.t"`},
		{"arg-var", `var v = o.t(() => {}, { j: 1 });`, `"o.t.j"`},
		{"arg-alone", `o.t(() => {});`, `-`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			prog, err := Parse("t.js", c.src)
			if err != nil {
				t.Fatal(err)
			}
			names, err := InferNames(c.src, prog.Source.Parse)
			if err != nil {
				t.Fatal(err)
			}
			col := fniCollector{text: c.src, names: names}
			for _, s := range prog.Body {
				col.VisitNode(s)
			}
			if got := strings.Join(col.out, "|"); got != c.want {
				t.Errorf("%s\n got: %s\nwant: %s", c.src, got, c.want)
			}
		})
	}
}
