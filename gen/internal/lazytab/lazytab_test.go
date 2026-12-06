package lazytab

import (
	"strings"
	"testing"
)

func TestRewritePerKey(t *testing.T) {
	src := `package p

var a = map[string]int{"x": 1}

var b = map[string]*loc{"fr": {n: 2}, "en": {n: 1}}
`
	out, err := Rewrite([]byte(src), "b")
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{
		`import "sync"`,
		`var a = sync.OnceValue(func() map[string]int { return map[string]int{"x": 1} })`,
		"var b = cldrTable[loc]{keys: []string{\n\t\"en\", \"fr\",\n}, build: func(tag string) *loc {",
		"case \"en\":\n\t\treturn &loc{n: 1}",
		"case \"fr\":\n\t\treturn &loc{n: 2}",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if _, err := Rewrite([]byte(src), "c"); err == nil {
		t.Error("no error for a per-key table the source does not have")
	}
}
