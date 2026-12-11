package js

import (
	"strings"
	"testing"
)

// classCallRT makes a runtime of opts whose class call callback throws "construct NAME" for a class
// called without new, but for one named Plain, which it leaves to the spec's TypeError.
func classCallRT(t *testing.T, opts ...Option) *Runtime {
	t.Helper()
	r := newRT(t, opts...)
	r.SetClassCallCallback(func(class Value) error {
		name, err := class.Get("name")
		if err != nil {
			return err
		}
		if name.String() == "Plain" {
			return nil
		}
		return r.ThrowTypeError("construct %s", name.String())
	})
	return r
}

// TestClassCallCallback: a class constructor called without new throws the error the class call
// callback gives, called directly, through call, apply, Reflect.apply and a bound function, in a
// loop that tiers it up, and from Go; a class it gives no error for throws the spec's TypeError, and
// new and super() construct as before. Each tier.
func TestClassCallCallback(t *testing.T) {
	for _, tier := range undetectableTiers {
		t.Run(tier.name, func(t *testing.T) {
			r := classCallRT(t, tier.opts...)
			got := must(t)(r.RunString(`
				class Host { constructor(a) { this.a = a; } }
				class Sub extends Host { constructor() { super(7); } }
				class Plain {}
				const call = f => { try { f(); return 'returned'; } catch (e) { return e.constructor.name + ': ' + e.message; } };
				const runs = [];
				for (let i = 0; i < 200; i++) {
					runs.push([call(() => Host()), call(() => Host.call(null)), call(() => Host.apply(null, [])),
						call(() => Reflect.apply(Host, null, [])), call(() => Host.bind(null)()), call(() => Sub()),
						call(() => Plain()), new Host(1).a, new Sub().a].join(' | '));
				}
				runs.every(r => r === runs[0]) ? runs[0] : runs.find(r => r !== runs[0])`)).String()
			want := "TypeError: construct Host | TypeError: construct Host | TypeError: construct Host | " +
				"TypeError: construct Host | TypeError: construct Host | TypeError: construct Sub | " +
				"TypeError: Class constructor Plain cannot be invoked without 'new' | 1 | 7"
			if got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
			host := must(t)(r.RunString(`Host`))
			if _, err := r.Call(host, Value{}); err == nil || !strings.Contains(err.Error(), "construct Host") {
				t.Errorf("a call from Go: %v", err)
			}
		})
	}
}

// TestClassCallCallbackRealm: the callback's error is made in the realm of the class called, as
// the spec's TypeError is, whichever realm calls it.
func TestClassCallCallbackRealm(t *testing.T) {
	r := classCallRT(t)
	g := must(t)(r.NewContext(nil))
	other := must(t)(r.RunScriptInContext(g, "t.js", `class Other {}; ({ Other, TypeError })`, Value{}))
	if err := r.Set("other", other); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`try { other.Other(); 'returned' } catch (e) { [e.message, e instanceof other.TypeError, e instanceof TypeError].join() }`)).String()
	if want := "construct Other,true,false"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// TestClassCallCallbackRemoved: with the callback removed a class constructor called without new
// throws the spec's TypeError again.
func TestClassCallCallbackRemoved(t *testing.T) {
	r := classCallRT(t)
	r.SetClassCallCallback(nil)
	got := must(t)(r.RunString(`class Host {}; try { Host() } catch (e) { e.message }`)).String()
	if want := "Class constructor Host cannot be invoked without 'new'"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
