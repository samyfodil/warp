package js

import (
	"strings"
	"testing"
)

// A host frame shows in a trace above the JS frames that were running when InFrame began and below
// the JS frames entered inside it; a CallSite answers its name and script.
func TestInFrame(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`
		function inner() { return new Error("x").stack; }
		function sites() {
			const prev = Error.prepareStackTrace;
			Error.prepareStackTrace = (e, s) => s.map(c => c.getFunctionName() + "@" + c.getFileName() + ":" + c.getLineNumber()).join(" ");
			try { return new Error("y").stack; } finally { Error.prepareStackTrace = prev; }
		}`); err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	call := func(name string) string {
		fn, err := g.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		v, err := fn.Call(Value{})
		if err != nil {
			t.Fatal(err)
		}
		return v.String()
	}

	var alone Value
	if err := r.InFrame("outer", "node:internal/x", func() error {
		e, err := r.NewError("Error", "go")
		alone = e
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if s, err := alone.Get("stack"); err != nil || s.String() != "Error: go\n    at outer (node:internal/x)" {
		t.Errorf("stack of an error made in a host frame = %q, %v", s.String(), err)
	}

	var stack, sites string
	if err := r.InFrame("outer", "node:internal/x", func() error {
		return r.InFrame("middle", "node:internal/y", func() error {
			stack, sites = call("inner"), call("sites")
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(stack, "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[1], "    at inner (") ||
		lines[2] != "    at middle (node:internal/y)" || lines[3] != "    at outer (node:internal/x)" {
		t.Errorf("stack =\n%s", stack)
	}
	if want := " middle@node:internal/y:null outer@node:internal/x:null"; !strings.HasSuffix(sites, want) {
		t.Errorf("call sites = %q, want suffix %q", sites, want)
	}

	if s := call("inner"); strings.Contains(s, "outer") || strings.Contains(s, "middle") {
		t.Errorf("host frames outlived InFrame:\n%s", s)
	}
}
