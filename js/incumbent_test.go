package js

import (
	"slices"
	"strings"
	"testing"
)

// TestIncumbentGlobal: a host function, which runs in the context it was made in, learns which
// context's code called it: the innermost JS function's, or its script's at top level, through
// builtins, eval, jobs and an await, on each tier; with no JS on the stack, the running context's.
func TestIncumbentGlobal(t *testing.T) {
	for _, tier := range undetectableTiers {
		t.Run(tier.name, func(t *testing.T) {
			r, err := New(tier.opts...)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			main, err := r.GlobalObject()
			if err != nil {
				t.Fatal(err)
			}
			main = main.Keep()
			other, err := r.NewContext(nil)
			if err != nil {
				t.Fatal(err)
			}
			other = other.Keep()
			var seen []string
			who := func() string {
				g, err := r.IncumbentGlobal()
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case g.StrictEquals(main):
					return "main"
				case g.StrictEquals(other):
					return "other"
				}
				return "?"
			}
			f, err := r.NewLentFunction("who", func(c FunctionCall) (Value, error) {
				seen = append(seen, c.Argument(0).String()+"="+who())
				return Value{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := main.Set("who", f); err != nil {
				t.Fatal(err)
			}
			if err := main.Set("other", other); err != nil {
				t.Fatal(err)
			}
			if _, err := r.RunString(`function viaMain(tag) { who(tag); }`); err != nil {
				t.Fatal(err)
			}
			err = r.InContext(other, func() error {
				if err := other.Set("main", main); err != nil {
					return err
				}
				_, err := r.RunString(`
main.who('top');
function call(tag) { main.who(tag); }
for (let i = 0; i < 300; i++) call(i < 299 ? 'warm' : 'hot');
main.viaMain('viaMain');
[1].forEach(() => main.who('callback'));
[1].forEach(main.who.bind(null, 'builtin'));
eval("main.who('eval')");
Promise.resolve().then(() => main.who('job'));
(async () => { await null; main.who('await'); })();
`)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.PerformMicrotaskCheckpoint(); err != nil {
				t.Fatal(err)
			}
			if _, err := r.RunString(`who('main'); other.eval("main.who('other eval')")`); err != nil {
				t.Fatal(err)
			}
			got := strings.Join(slices.Compact(seen), " ")
			want := "top=other warm=other hot=other viaMain=main callback=other builtin=other eval=other job=other await=other main=main other eval=other"
			if got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
			if g := who(); g != "main" {
				t.Errorf("no JS: %s", g)
			}
			r.InContext(other, func() error {
				if g := who(); g != "other" {
					t.Errorf("no JS, other entered: %s", g)
				}
				return nil
			})
		})
	}
}
