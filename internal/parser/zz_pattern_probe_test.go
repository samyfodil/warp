package parser

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/token"
)

func probeParsePattern(src string, mode patternMode) (ast.Pat, *_parser) {
	p := newParser("probe.js", src)
	p.openScope()
	p.next()
	pat := p.parsePattern(mode)
	return pat, p
}

func dumpPat(p ast.Pat) string {
	if p == nil {
		return "<nil>"
	}
	switch p := p.(type) {
	case *ast.IdentPat:
		return "Ident(" + p.Name + ")"
	case *ast.MemberPat:
		return fmt.Sprintf("Member(%T)", p.Member.Obj)
	case *ast.PrivateMemberPat:
		return "PrivateMember(#" + p.Name + ")"
	case *ast.SuperMemberPat:
		return "SuperMember(" + p.Key + ")"
	case *ast.ArrayPat:
		s := "Array["
		for i, e := range p.Elems {
			if i > 0 {
				s += ", "
			}
			if e.Pat == nil {
				s += "<elision>"
			} else {
				s += dumpPat(e.Pat)
				if e.Default != nil {
					s += "=<default>"
				}
			}
		}
		if p.Rest != "" {
			s += ", ...ŧ" + p.Rest
		}
		if p.RestPat != nil {
			s += ", ...ŧ" + dumpPat(p.RestPat)
		}
		return s + "]"
	case *ast.ObjectPat:
		s := "Object{"
		for i, pr := range p.Props {
			if i > 0 {
				s += ", "
			}
			if pr.Computed {
				s += "[computed]"
			} else {
				s += pr.Key
			}
			s += ": " + dumpPat(pr.Value)
			if pr.Default != nil {
				s += "=<default>"
			}
		}
		if p.Rest != "" {
			s += ", ...ŧ" + p.Rest
		}
		if p.RestPat != nil {
			s += ", ...ŧ" + dumpPat(p.RestPat)
		}
		return s + "}"
	case *ast.InvalidPat:
		return "INVALID"
	default:
		return fmt.Sprintf("%T", p)
	}
}

func TestZZParsePatternBinding(t *testing.T) {
	cases := []struct{ src, want string }{
		{"a", "Ident(a)"},
		{"[a, b]", "Array[Ident(a), Ident(b)]"},
		{"[a, , b]", "Array[Ident(a), <elision>, Ident(b)]"},
		{"[a = 1, b]", "Array[Ident(a)=<default>, Ident(b)]"},
		{"[a, ...rest]", "Array[Ident(a), ...ŧrest]"},
		{"[a, ...[b, c]]", "Array[Ident(a), ...ŧArray[Ident(b), Ident(c)]]"},
		{"{a, b}", "Object{a: Ident(a), b: Ident(b)}"},
		{"{a: x, b: y}", "Object{a: Ident(x), b: Ident(y)}"},
		{"{a = 1, b}", "Object{a: Ident(a)=<default>, b: Ident(b)}"},
		{"{a: [x, y], ...rest}", "Object{a: Array[Ident(x), Ident(y)], ...ŧrest}"},
		{"{[k]: v}", "Object{[computed]: Ident(v)}"},
		{"[{a}, [b]]", "Array[Object{a: Ident(a)}, Array[Ident(b)]]"},
	}
	for _, c := range cases {
		pat, p := probeParsePattern(c.src, bindingPattern)
		if err := p.errors.Err(); err != nil {
			t.Errorf("%q: unexpected errors: %v", c.src, err)
			continue
		}
		got := dumpPat(pat)
		if got != c.want {
			t.Errorf("%q: got %s, want %s", c.src, got, c.want)
		}
	}
}

// parseBindingIdentifierLeaf consumes exactly one BindingIdentifier and leaves `.b` for the
// enclosing production, so rejecting a member-shaped binding target is a statement-level early error;
// see TestZZBindingMemberRejectedEndToEnd.
func TestZZParsePatternBindingLeafStopsAtIdentifier(t *testing.T) {
	pat, p := probeParsePattern("a.b", bindingPattern)
	if err := p.errors.Err(); err != nil {
		t.Errorf("parsePattern itself must not error here, got: %v", err)
	}
	if got := dumpPat(pat); got != "Ident(a)" {
		t.Errorf("expected Ident(a), got %s", got)
	}
	// The trailing `.b` must be left unconsumed for the caller to reject.
	if p.token != token.PERIOD {
		t.Errorf("expected the leaf parse to stop at `.`, got %v", p.token)
	}
}

func TestZZParsePatternAssignment(t *testing.T) {
	cases := []struct{ src, want string }{
		{"a", "Ident(a)"},
		{"a.b", "Member(*ast.Ident)"},
		{"a[0]", "Member(*ast.Ident)"},
		{"[a.b, c]", "Array[Member(*ast.Ident), Ident(c)]"},
		{"{x: a.b}", "Object{x: Member(*ast.Ident)}"},
		{"[a, ...b.c]", "Array[Ident(a), ...ŧMember(*ast.Ident)]"},
	}
	for _, c := range cases {
		pat, p := probeParsePattern(c.src, assignmentPattern)
		if err := p.errors.Err(); err != nil {
			t.Errorf("%q: unexpected errors: %v", c.src, err)
			continue
		}
		got := dumpPat(pat)
		if got != c.want {
			t.Errorf("%q: got %s, want %s", c.src, got, c.want)
		}
	}
}

func TestZZParsePatternRestNotLast(t *testing.T) {
	_, p := probeParsePattern("[a, ...b, c]", bindingPattern)
	if p.errors.Err() == nil {
		t.Errorf("expected 'Rest element must be last element' error, got none")
	}
	// Must still consume through the matching `]` — no cascading unrelated error.
	if p.token != token.EOF {
		t.Errorf("expected EOF after recovery, got %v", p.token)
	}
}
