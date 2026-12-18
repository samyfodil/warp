package js

import (
	"errors"
	"strings"
	"testing"
)

// Equals is the == operator: each pair compares as the script's own == does, an object's conversion
// runs its valueOf, and a throw from it comes back as the *Exception.
func TestEquals(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var log = []; var o = { valueOf() { log.push("valueOf"); return 1; } };`))
	for _, p := range [][2]string{
		{`1`, `"1"`}, {`null`, `undefined`}, {`null`, `0`}, {`NaN`, `NaN`}, {`0`, `-0`}, {`true`, `1`},
		{`1n`, `"1"`}, {`2n`, `2`}, {`"a"`, `"b"`}, {`({})`, `"[object Object]"`}, {`o`, `1`}, {`o`, `o`},
		{`[1]`, `1`}, {`Symbol.iterator`, `Symbol.iterator`}, {`undefined`, `false`}, {`""`, `0`},
	} {
		must(t)(r.RunString(`log.length = 0`))
		eq, err := r.Equals(must(t)(r.RunString(p[0])), must(t)(r.RunString(p[1])))
		if err != nil {
			t.Fatalf("%s == %s: %v", p[0], p[1], err)
		}
		got := map[bool]string{true: "true", false: "false"}[eq] + " " + must(t)(r.RunString(`log.join()`)).String()
		must(t)(r.RunString(`log.length = 0`))
		want := must(t)(r.RunString(`String(` + p[0] + ` == ` + p[1] + `) + " " + log.join()`)).String()
		if got != want {
			t.Errorf("Equals(%s, %s) = %q, want %q", p[0], p[1], got, want)
		}
	}
	_, err := r.Equals(must(t)(r.RunString(`({ valueOf() { throw new RangeError("vo"); } })`)), must(t)(r.RunString(`1`)))
	var ex *Exception
	if !errors.As(err, &ex) || !strings.HasPrefix(ex.Message(), "RangeError: vo") {
		t.Errorf("Equals with a throwing valueOf = %v, want a throw of RangeError: vo", err)
	}
}
