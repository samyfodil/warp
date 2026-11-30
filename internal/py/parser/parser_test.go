package parser

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	mod, err := Parse("def f(a, b):\n    if a < b <= 3 and not b:\n        return -a ** 2\n    elif a:\n        x = y = 'p' \"q\"\n    else:\n        pass\n    return (a,\n            b)\nwhile 1: break\nfor i in range(0x10, 1_000, -2): continue\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(mod.Body) != 3 {
		t.Fatalf("%d statements, want 3", len(mod.Body))
	}
	d := mod.Body[0].(*FunctionDef)
	if d.Name != "f" || len(d.Args.Args) != 2 || len(d.Body) != 2 {
		t.Fatalf("def: %+v", d)
	}
	cond := d.Body[0].(*If)
	and := cond.Test.(*BoolOp)
	if c := and.Values[0].(*Compare); len(c.Ops) != 2 || c.Ops[1] != "<=" {
		t.Errorf("chain: %+v", c)
	}
	neg := cond.Body[0].(*Return).Value.(*UnaryOp)
	if pow := neg.Operand.(*BinOp); neg.Op != "-" || pow.Op != "**" {
		t.Errorf("-a ** 2 must parse as -(a ** 2): %+v", neg)
	}
	as := cond.Else[0].(*If).Body[0].(*Assign)
	if len(as.Targets) != 2 || as.Value.(*Str).S != "pq" {
		t.Errorf("chained assignment of concatenated strings: %+v", as)
	}
	if tu := d.Body[1].(*Return).Value.(*Tuple); len(tu.Elts) != 2 {
		t.Errorf("parenthesized tuple across lines: %+v", tu)
	}
	if d := mustExpr(t, "{'a': 1, 2: [3, (4,)],}").(*Dict); len(d.Keys) != 2 || d.Values[1].(*List).Elts[1].(*Tuple).Elts[0].(*Int).V != 4 {
		t.Errorf("dict display: %+v", d)
	}
	if d := mustExpr(t, "{}").(*Dict); len(d.Keys) != 0 {
		t.Errorf("empty dict: %+v", d)
	}
	if s := mustExpr(t, "{1, (2, 3),}").(*Set); len(s.Elts) != 2 {
		t.Errorf("set display: %+v", s)
	}
	sl := mustExpr(t, "a[1:, ::-1, :2:]").(*Subscript).Index.(*Tuple)
	if a, b, c := sl.Elts[0].(*Slice), sl.Elts[1].(*Slice), sl.Elts[2].(*Slice); a.Lower == nil || a.Upper != nil || a.Step != nil ||
		b.Lower != nil || b.Upper != nil || b.Step.(*UnaryOp).Op != "-" || c.Upper.(*Int).V != 2 || c.Step != nil {
		t.Errorf("slices: %+v", sl.Elts)
	}
	lc := mustExpr(t, "[x if x else y for x, y in z if x if y for w in x]").(*ListComp)
	if len(lc.Generators) != 2 || len(lc.Generators[0].Ifs) != 2 || lc.Generators[0].Target.(*Tuple) == nil {
		t.Errorf("list comprehension: %+v", lc)
	}
	if _, ok := lc.Elt.(*IfExp); !ok {
		t.Errorf("comprehension element: %+v", lc.Elt)
	}
	if dc := mustExpr(t, "{k: v for k, v in d}").(*DictComp); dc.Key.(*Name).Id != "k" {
		t.Errorf("dict comprehension: %+v", dc)
	}
	if g := mustExpr(t, "f(x for x in y)").(*Call).Args[0].(*GeneratorExp); g.Elt.(*Name).Id != "x" {
		t.Errorf("generator argument: %+v", g)
	}
	if _, ok := mustExpr(t, "(x for x in y)").(*GeneratorExp); !ok {
		t.Errorf("parenthesized generator")
	}
	f := mod.Body[2].(*For)
	args := f.Iter.(*Call).Args
	if args[0].(*Int).V != 16 || args[1].(*Int).V != 1000 || args[2].(*UnaryOp).Op != "-" {
		t.Errorf("range args: %+v", args)
	}
}

func TestParseTry(t *testing.T) {
	mod, err := Parse("try:\n    raise E(1) from c\nexcept (A, B) as e:\n    raise\nexcept:\n    assert x, 'm'\nelse:\n    pass\nfinally:\n    pass\n")
	if err != nil {
		t.Fatal(err)
	}
	tr := mod.Body[0].(*Try)
	if len(tr.Handlers) != 2 || tr.Handlers[0].Name != "e" || tr.Handlers[1].Type != nil || len(tr.Else) != 1 || len(tr.Finally) != 1 {
		t.Fatalf("try: %+v", tr)
	}
	if r := tr.Body[0].(*Raise); r.Exc.(*Call) == nil || r.Cause.(*Name).Id != "c" {
		t.Errorf("raise from: %+v", r)
	}
	if r := tr.Handlers[0].Body[0].(*Raise); r.Exc != nil || r.Cause != nil {
		t.Errorf("bare raise: %+v", r)
	}
	if a := tr.Handlers[1].Body[0].(*Assert); a.Msg.(*Str).S != "m" {
		t.Errorf("assert: %+v", a)
	}
}

func TestParseParameters(t *testing.T) {
	mod, err := Parse("def f(a, b=1, /, c=2, *args, d, e=3, **kw):\n    g(1, *x, k=2, **y)\n")
	if err != nil {
		t.Fatal(err)
	}
	d := mod.Body[0].(*FunctionDef)
	a := d.Args
	if len(a.PosOnly) != 2 || len(a.Args) != 1 || len(a.Defaults) != 2 || a.VarArg != "args" || len(a.KwOnly) != 2 ||
		a.KwDefaults[0] != nil || a.KwDefaults[1].(*Int).V != 3 || a.KwArg != "kw" {
		t.Fatalf("parameters: %+v", a)
	}
	c := d.Body[0].(*ExprStmt).Value.(*Call)
	if len(c.Args) != 2 || c.Args[1].(*Starred) == nil || len(c.Keywords) != 2 || c.Keywords[0].Arg != "k" || c.Keywords[1].Arg != "" {
		t.Fatalf("call: %+v", c)
	}
}

func TestParseClosures(t *testing.T) {
	mod, err := Parse("@a\n@b(1)\ndef f():\n    nonlocal x, y\n    return lambda p, *q, r=1: p\n")
	if err != nil {
		t.Fatal(err)
	}
	d := mod.Body[0].(*FunctionDef)
	if len(d.Decorators) != 2 || d.Decorators[1].(*Call) == nil {
		t.Fatalf("decorators: %+v", d.Decorators)
	}
	if n := d.Body[0].(*Nonlocal); len(n.Names) != 2 {
		t.Errorf("nonlocal: %+v", n)
	}
	l := d.Body[1].(*Return).Value.(*Lambda)
	if len(l.Args.Args) != 1 || l.Args.VarArg != "q" || len(l.Args.KwOnly) != 1 || l.Body.(*Name).Id != "p" {
		t.Errorf("lambda: %+v", l.Args)
	}
}

func TestParseFString(t *testing.T) {
	j := mustExpr(t, `"a" f"b{x!r:>{w}}c{y=}" 'd'`).(*JoinedStr)
	if len(j.Values) != 5 {
		t.Fatalf("parts: %+v", j.Values)
	}
	if s := j.Values[0].(*Str); s.S != "ab" {
		t.Errorf("leading literal: %q", s.S)
	}
	fv := j.Values[1].(*FormattedValue)
	if fv.Conv != 'r' || fv.Value.(*Name).Id != "x" || len(fv.Spec.Values) != 2 {
		t.Errorf("field: %+v spec %+v", fv, fv.Spec)
	}
	if s := j.Values[2].(*Str); s.S != "cy=" {
		t.Errorf("literal and debug text: %q", s.S)
	}
	if d := j.Values[3].(*FormattedValue); d.Conv != 'r' {
		t.Errorf("debug conversion: %+v", d)
	}
	if s := j.Values[4].(*Str); s.S != "d" {
		t.Errorf("trailing literal: %q", s.S)
	}
	if n := mustExpr(t, `f"{'{'}{"}"}"`).(*JoinedStr); len(n.Values) != 2 {
		t.Errorf("nested quotes: %+v", n.Values)
	}
}

func TestParseYield(t *testing.T) {
	mod, err := Parse("def g():\n    yield\n    x = yield 1, 2\n    y = yield from h()\n    z = (yield)\n")
	if err != nil {
		t.Fatal(err)
	}
	b := mod.Body[0].(*FunctionDef).Body
	if y := b[0].(*ExprStmt).Value.(*Yield); y.Value != nil {
		t.Errorf("bare yield: %+v", y)
	}
	if y := b[1].(*Assign).Value.(*Yield); y.Value.(*Tuple) == nil {
		t.Errorf("yield tuple: %+v", y)
	}
	if y := b[2].(*Assign).Value.(*YieldFrom); y.Value.(*Call) == nil {
		t.Errorf("yield from: %+v", y)
	}
	if y := b[3].(*Assign).Value.(*Yield); y.Value != nil {
		t.Errorf("parenthesized yield: %+v", y)
	}
}

func TestParseImports(t *testing.T) {
	mod, err := Parse("import a, b.c as d\nfrom m import (x, y as z,)\nfrom n import *\n")
	if err != nil {
		t.Fatal(err)
	}
	im := mod.Body[0].(*Import)
	if len(im.Names) != 2 || im.Names[1].Name != "b.c" || im.Names[1].AsName != "d" {
		t.Errorf("import: %+v", im.Names)
	}
	fr := mod.Body[1].(*ImportFrom)
	if fr.Module != "m" || len(fr.Names) != 2 || fr.Names[1].Name != "y" || fr.Names[1].AsName != "z" {
		t.Errorf("from import: %+v", fr)
	}
	if st := mod.Body[2].(*ImportFrom); st.Names[0].Name != "*" {
		t.Errorf("star import: %+v", st)
	}
	rel, err := Parse("from . import x\nfrom ..a.b import c\nfrom ... import d\n")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []ImportFrom{{Level: 1}, {Level: 2, Module: "a.b"}, {Level: 3}} {
		got := rel.Body[i].(*ImportFrom)
		if got.Level != want.Level || got.Module != want.Module {
			t.Errorf("relative import %d: level %d module %q, want %d %q", i, got.Level, got.Module, want.Level, want.Module)
		}
	}
}

func TestParseAnnotations(t *testing.T) {
	mod, err := Parse("def f(a: int, *b: str, c: 'x' = 1, **d: dict) -> list[int]:\n    x: int = 5\n    y: float\n    return a\n")
	if err != nil {
		t.Fatal(err)
	}
	d := mod.Body[0].(*FunctionDef)
	if len(d.Args.Args) != 1 || d.Args.VarArg != "b" || d.Args.KwOnly[0] != "c" || d.Args.KwArg != "d" {
		t.Errorf("annotated parameters: %+v", d.Args)
	}
	if a, ok := d.Body[0].(*AnnDecl); !ok || a.Id != "x" {
		t.Errorf("annotated name: %+v", d.Body[0])
	}
	if a := d.Body[1].(*Assign); a.Value.(*Int).V != 5 {
		t.Errorf("annotated assignment: %+v", a)
	}
	if a, ok := d.Body[2].(*AnnDecl); !ok || a.Id != "y" || len(d.Body) != 4 {
		t.Errorf("bare annotation: %+v", d.Body[2:])
	}
}

func TestParseBytes(t *testing.T) {
	mod, err := Parse("x = b'a\\x00\\xff\\u0041' rb'\\n' B\"z\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if b := mod.Body[0].(*Assign).Value.(*Bytes); b.S != "a\x00\xff\\u0041\\nz" {
		t.Errorf("bytes literal: %q", b.S)
	}
}

func TestParseClassKeywords(t *testing.T) {
	mod, err := Parse("class C(A, *more, metaclass=M, **kw):\n    pass\n")
	if err != nil {
		t.Fatal(err)
	}
	c := mod.Body[0].(*ClassDef)
	if len(c.Bases) != 2 || len(c.Keywords) != 2 || c.Keywords[0].Arg != "metaclass" || c.Keywords[1].Arg != "" {
		t.Errorf("class keywords: %+v", c)
	}
	if _, ok := c.Bases[1].(*Starred); !ok {
		t.Errorf("starred base: %+v", c.Bases[1])
	}
}

func TestParseAsync(t *testing.T) {
	mod, err := Parse("async def f(x):\n    async for a in x:\n        await a\n    async with x as y:\n        return await y ** 2\n")
	if err != nil {
		t.Fatal(err)
	}
	d := mod.Body[0].(*FunctionDef)
	loop := d.Body[0].(*For)
	with := d.Body[1].(*With)
	if !d.Async || !loop.Async || !with.Async {
		t.Fatalf("async flags: def %v for %v with %v", d.Async, loop.Async, with.Async)
	}
	if _, ok := loop.Body[0].(*ExprStmt).Value.(*Await); !ok {
		t.Errorf("await statement: %+v", loop.Body[0])
	}
	if p, ok := with.Body[0].(*Return).Value.(*BinOp); !ok || p.Op != "**" {
		t.Errorf("await binds tighter than **: %+v", with.Body[0])
	} else if _, ok := p.Left.(*Await); !ok {
		t.Errorf("await operand: %+v", p.Left)
	}
}

func TestParseMatch(t *testing.T) {
	mod, err := Parse("match = 1\nmatch(x)\nmatch x, y:\n    case [a, *rest] | (a, *rest) if a:\n        pass\n    case {'k': 1, **kw}:\n        pass\n    case P(1, y=_) as p:\n        pass\n    case -1 | None | m.C:\n        pass\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mod.Body[0].(*Assign); !ok {
		t.Errorf("match as a name: %+v", mod.Body[0])
	}
	if _, ok := mod.Body[1].(*ExprStmt); !ok {
		t.Errorf("match as a call: %+v", mod.Body[1])
	}
	m := mod.Body[2].(*Match)
	if _, ok := m.Subject.(*Tuple); !ok || len(m.Cases) != 4 {
		t.Fatalf("match: %+v", m)
	}
	or := m.Cases[0].Pattern.(*MatchOr)
	if seq := or.Patterns[1].(*MatchSequence); len(seq.Patterns) != 2 || seq.Patterns[1].(*MatchStar).Name != "rest" || m.Cases[0].Guard == nil {
		t.Errorf("sequence pattern: %+v", or)
	}
	if mp := m.Cases[1].Pattern.(*MatchMapping); len(mp.Keys) != 1 || mp.Rest != "kw" {
		t.Errorf("mapping pattern: %+v", mp)
	}
	as := m.Cases[2].Pattern.(*MatchAs)
	if cl := as.Pattern.(*MatchClass); as.Name != "p" || len(cl.Patterns) != 1 || cl.KwdAttrs[0] != "y" {
		t.Errorf("class pattern: %+v", as)
	}
	vals := m.Cases[3].Pattern.(*MatchOr).Patterns
	if _, ok := vals[1].(*MatchSingleton); !ok || len(vals) != 3 {
		t.Errorf("value patterns: %+v", vals)
	}
}

func TestParseErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"if 1:\nx = 1\n", "expected an indented block"},
		{"if 1:\n    x = 1\n  y = 2\n", "unindent does not match"},
		{"x = 'abc\n", "unterminated string"},
		{"1 = x\n", "cannot assign"},
		{"x = 012\n", "leading zeros"},
		{"x = *a\n", "can't use starred expression here"},
		{"def f():\n    async for a in b:\n        pass\n", "'async for' outside async function"},
		{"x = b'a' 'b'\n", "cannot mix bytes and nonbytes literals"},
		{"x = 'a' b'b'\n", "cannot mix bytes and nonbytes literals"},
		{"x = b'\xc3\xa9'\n", "bytes can only contain ASCII literal characters"},
		{"*a = 1\n", "starred assignment target must be in a list or tuple"},
		{"a, *b, *c = x\n", "multiple starred expressions in assignment"},
		{"x = [*a for a in b]\n", "iterable unpacking cannot be used in comprehension"},
		{"x = {**d for d in b}\n", "dict unpacking cannot be used in dict comprehension"},
		{"def f(a=1, b):\n    pass\n", "parameter without a default follows parameter with a default"},
		{"def f(*):\n    pass\n", "named arguments must follow bare *"},
		{"f(a=1, 2)\n", "positional argument follows keyword argument"},
		{"f(a=1, a=2)\n", "keyword argument repeated: a"},
		{"@d\nx = 1\n", "a decorator must precede def or class"},
		{"x = f'{}'\n", "f-string: valid expression required before '}'"},
		{"x = f'a}'\n", "f-string: single '}' is not allowed"},
		{"x = f'{x!z}'\n", "f-string: invalid conversion character"},
		{"a, b: int = 1, 2\n", "only single target (not tuple) can be annotated"},
		{"try:\n    pass\nexcept:\n    pass\nexcept E:\n    pass\n", "default 'except:' must be last"},
		{"try:\n    pass\n", "expected 'except' or 'finally' block"},
		{"try:\n    pass\nexcept A, B:\n    pass\n", "multiple exception types must be parenthesized"},
		{"try:\n    pass\nexcept* A:\n    pass\nexcept B:\n    pass\n", "cannot have both 'except' and 'except*' on the same 'try'"},
		{"try:\n    pass\nexcept*:\n    pass\n", "expected one or more exception types"},
		{"def f():\n    try:\n        pass\n    except* A:\n        return 1\n", "'break', 'continue' and 'return' cannot appear in an except* block"},
		{"for i in x:\n    try:\n        pass\n    except* A:\n        break\n", "'break', 'continue' and 'return' cannot appear in an except* block"},
		{"match x:\n    case f'{x}':\n        pass\n", "patterns may only match literals and attribute lookups"},
		{"match x:\n    case 1 + 2:\n        pass\n", "imaginary number required in complex literal"},
		{"match x:\n    case P(a=1, b):\n        pass\n", "positional patterns follow keyword patterns"},
	} {
		_, err := Parse(c.src)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err = %v, want %q", c.src, err, c.want)
		}
	}
}

func mustExpr(t *testing.T, src string) Expr {
	t.Helper()
	mod, err := Parse("x = " + src + "\n")
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	return mod.Body[0].(*Assign).Value
}
