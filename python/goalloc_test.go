package python

import (
	"strings"
	"testing"
)

// A host reads a str without a Go string of it (AppendString), a short one through StrOf's table,
// and pins a Value with one allocation less than taking the cleanup's method value each time made.
//
// Ablate: Value.Str reads a str with r.Str again, StrOf copies a short text again, AppendString goes
// through Str, wrapPinned passes rt.dead.add; each count rises by one.
func TestStringReadsNoGoAlloc(t *testing.T) {
	rt, _ := newRT(t)
	long := strings.Repeat("a string longer than the short ones ", 2)
	lv, err := rt.ToValue(long)
	if err != nil {
		t.Fatal(err)
	}
	sv, err := rt.ToValue("data")
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if n := testing.AllocsPerRun(100, func() { got = sv.String() }); n != 0 || got != "data" {
		t.Errorf("String of a short str allocated %v times, want 0 (%q)", n, got)
	}
	other, _ := rt.ToValue("date")
	for range 3 {
		if sv.String() != "data" || other.String() != "date" || lv.String() != long {
			t.Fatal("short texts crossed")
		}
	}
	buf := make([]byte, 0, 128)
	if n := testing.AllocsPerRun(100, func() { buf, err = lv.AppendString(buf[:0]) }); n != 0 || err != nil || string(buf) != long {
		t.Errorf("AppendString allocated %v times, want 0 (%q %v)", n, buf, err)
	}
	for _, src := range []string{`"da" + "ta" * 20`, `""`, `"\u00e9\U0001f600"`, `"\ud800"`, `42`, `None`, `[1, "x"]`, `type("S", (str,), {"__str__": lambda s: "own"})("base")`} {
		x, err := rt.Eval(src)
		if err != nil {
			t.Fatal(err)
		}
		want, err := x.Str()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := x.AppendString([]byte("pre:")); err != nil || string(got) != "pre:"+want {
			t.Errorf("%s: AppendString %q, Str %q (%v)", src, got, want, err)
		}
	}
	if got, err := (Value{}).AppendString(nil); err != nil || string(got) != "None" {
		t.Errorf("AppendString of the zero Value = %q %v", got, err)
	}

	const calls = 100
	var rbuf []byte
	for name, fn := range map[string]RawFunc{
		"rappend": func(c RawCall) (Raw, error) {
			var err error
			rbuf, err = c.AppendString(rbuf[:0], c.Arg(0))
			if err != nil {
				return Raw{}, err
			}
			return c.Int(int64(len(rbuf)))
		},
		"rshort": func(c RawCall) (Raw, error) {
			s, err := c.Str(c.Arg(0))
			if err != nil {
				return Raw{}, err
			}
			return c.Int(int64(len(s)))
		},
	} {
		f, err := rt.NewRawFunc(name, fn)
		if err != nil {
			t.Fatal(err)
		}
		if err := rt.Set(name, f); err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.Exec("reads", "L = 'a string argument longer than the short ones'\ndef loop(f, s, n):\n    k = 0\n    for i in range(n):\n        k += f(s)\n    return k\n"); err != nil {
		t.Fatal(err)
	}
	loop, err := rt.Get("loop")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ f, s string }{{"rappend", "L"}, {"rshort", "'name'"}} {
		args, err := rt.Eval("(" + c.f + ", " + c.s + ")")
		if err != nil {
			t.Fatal(err)
		}
		items, _ := args.Iterate()
		want, _ := items[1].Str()
		run := func() {
			if k, err := loop.CallAny(items[0], items[1], calls); err != nil {
				t.Fatal(err)
			} else if n, _ := k.Int64(); n != int64(calls*len(want)) {
				t.Fatalf("%s: %d, want %d", c.f, n, calls*len(want))
			}
		}
		run()
		if n := testing.AllocsPerRun(20, run); n >= calls {
			t.Errorf("%d calls of %s(%s) allocated %v times, want none per call", calls, c.f, c.s, n)
		}
	}

	// Pinning a Value: the pin and what AddCleanup allocates for its argument and itself.
	if n := testing.AllocsPerRun(100, func() { rt.ToValue(long) }); n > 3 {
		t.Errorf("ToValue of a str allocated %v times, want at most 3", n)
	}
}
