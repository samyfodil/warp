package js

import (
	"strings"
	"testing"
)

func TestThrowRendersOnRead(t *testing.T) {
	r := newRT(t)
	var held *Exception
	r.Set("fail", Func(func(c FunctionCall) (Value, error) {
		e := must(t)(r.NewError("TypeError", "bad"))
		held = r.Throw(e)
		return Value{}, held
	}))
	got := must(t)(r.RunString(`
		var formats = 0;
		Error.prepareStackTrace = (e, sites) => (formats++, "formatted " + sites.length);
		function f() { fail() }
		try { f() } catch (e) {}
		var before = formats, s;
		try { f() } catch (e) { s = e.stack }
		before + " " + formats + " " + s`)).String()
	if got != "0 1 formatted 2" {
		t.Fatalf("caught throws: %q, want the stack formatted only when JS reads it", got)
	}
	must(t)(r.RunString(`delete Error.prepareStackTrace`))
	must(t)(r.RunString(`try { f() } catch (e) {}`))
	if msg := held.Message(); msg != "TypeError: bad" {
		t.Fatalf("Message %q", msg)
	}
	if s := held.Stack(); !strings.HasPrefix(s, "TypeError: bad\n    at f (") {
		t.Fatalf("Stack %q", s)
	}
	if e := held.Error(); !strings.HasPrefix(e, "TypeError: bad\n    at f (") {
		t.Fatalf("Error %q", e)
	}
}
