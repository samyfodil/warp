package js

import (
	"strings"
	"testing"
)

// RegExpLiteral makes what a script's literal makes: a new object each time, of RegExp.prototype,
// with the literal's source, flags and lastIndex, matching as it does, and the SyntaxError of a bad
// pattern.
func TestRegExpLiteral(t *testing.T) {
	r := newRT(t)
	check, err := r.RunString(`(a, b) => [a !== b, Object.getPrototypeOf(a) === RegExp.prototype, a.source, a.flags,
		a.lastIndex, Object.getOwnPropertyNames(a).join(), 'AbC'.replace(a, (c) => c.toLowerCase()),
		String(a) === String(/[A-Z]/g)].join(' ')`)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.RegExpLiteral("[A-Z]", "g")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.RegExpLiteral("[A-Z]", "g")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Call(check, Value{}, a, b)
	if err != nil {
		t.Fatal(err)
	}
	if want := "true true [A-Z] g 0 lastIndex abc true"; got.String() != want {
		t.Fatalf("got %q, want %q", got.String(), want)
	}
	if _, err := r.RegExpLiteral("(", ""); err == nil || !strings.Contains(err.Error(), "SyntaxError") {
		t.Fatalf("bad pattern: %v", err)
	}
}
