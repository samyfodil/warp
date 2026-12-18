package parser

import (
	"slices"
	"testing"
)

func TestParseExpressionAt(t *testing.T) {
	for _, c := range []struct {
		src   string
		start int
		end   int
		calls []string // each call's text, in the order noted
		bad   bool
	}{
		{src: "t('x', () => assert.ok(false));", end: 30, calls: []string{"assert.ok(false)", "t('x', () => assert.ok(false))"}},
		{src: "t('x', () => assert.ok(false));", start: 13, end: 29, calls: []string{"assert.ok(false)"}},
		{src: "assert.ok(\n  [1, 2].includes(3) &&\n    true,\n) + 1; next()", end: 50,
			calls: []string{"[1, 2].includes(3)", "assert.ok(\n  [1, 2].includes(3) &&\n    true,\n)"}},
		{src: "new Foo(a()).bar(b)", end: 19, calls: []string{"a()", "new Foo(a()).bar(b)"}},
		{src: "a?.b(c)?.(d)", end: 12, calls: []string{"a?.b(c)", "a?.b(c)?.(d)"}},
		{src: "(a.b)(c) , d()", end: 14, calls: []string{"(a.b)(c)", "d()"}},
		{src: "f`x${g()}`", end: 10, calls: []string{"g()"}},
		{src: "x = [0].forEach((y) => assert(y)) }", end: 33, calls: []string{"assert(y)", "[0].forEach((y) => assert(y))"}},
		{src: "const x = 1", bad: true},
		{src: "a(", bad: true},
		{src: "é(ö())", end: 8, calls: []string{"ö()", "é(ö())"}},
	} {
		end, calls, err := ParseExpressionAt(c.src, c.start)
		if c.bad {
			if err == nil {
				t.Errorf("%q: parsed, want an error", c.src)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q at %d: %v", c.src, c.start, err)
			continue
		}
		var got []string
		for _, s := range calls {
			got = append(got, c.src[s.Start:s.End])
		}
		if end != c.end || !slices.Equal(got, c.calls) {
			t.Errorf("%q at %d: end %d calls %q, want %d %q", c.src, c.start, end, got, c.end, c.calls)
		}
	}
}

func TestTokenStarts(t *testing.T) {
	for _, c := range []struct {
		src    string
		limit  int
		starts []int
		bad    bool
	}{
		{src: "a / b / c", limit: 100, starts: []int{0, 2, 4, 6, 8}},
		{src: "x = /[)]/g; y", limit: 100, starts: []int{0, 2, 4, 10, 12}},
		{src: "x = /a)/g; y", limit: 100, bad: true},
		{src: "f(/=[)]/) / 2", limit: 100, starts: []int{0, 1, 2, 8, 10, 12}},
		{src: "t(`it's ${a} x`, 1)", limit: 100, starts: []int{0, 1, 2, 10, 11, 15, 17, 18}},
		{src: "`${{a: 1}}` / 2", limit: 100, starts: []int{0, 3, 4, 5, 7, 8, 9, 12, 14}},
		{src: "a b c", limit: 2, starts: []int{0, 2}},
		{src: "a; 'abc", limit: 0, starts: []int{0}},
		{src: "a; 'abc", limit: 10, bad: true},
	} {
		starts, err := TokenStarts(c.src, c.limit)
		if c.bad {
			if err == nil {
				t.Errorf("%q: read, want an error", c.src)
			}
			continue
		}
		if err != nil || !slices.Equal(starts, c.starts) {
			t.Errorf("%q to %d: %v %v, want %v", c.src, c.limit, starts, err, c.starts)
		}
	}
}
