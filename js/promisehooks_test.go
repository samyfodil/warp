package js

import "testing"

// The init promise hook runs for the promise new Promise makes, as V8's PromiseConstructor runs it:
// before the executor, with no parent, for a subclass's construct too, and on machine code, where
// the hooks keep the constructor's kernel off.
//
// Ablate: drop the init hook in hostPromiseCtor.
func TestPromiseHookInitNewPromise(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			init, err := r.RunString(`var seen = []; (p, parent) => { seen.push('init ' + (p instanceof Promise) + ' ' + parent); }`)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SetPromiseHooks(init, Value{}, Value{}, Value{}); err != nil {
				t.Fatal(err)
			}
			v, err := r.RunString(`
class Sub extends Promise {}
function make() { return new Promise((res) => res(1)); }
for (let i = 0; i < 300; i++) make();
const hot = seen.length;
seen.length = 0;
new Promise((res) => { seen.push('executor'); res(1); });
new Sub(() => seen.push('sub executor'));
hot + ' | ' + seen.join(' | ')`)
			if err != nil {
				t.Fatal(err)
			}
			const want = "300 | init true undefined | executor | init true undefined | sub executor"
			if got := v.String(); got != want {
				t.Errorf("init hooks:\n got %s\nwant %s", got, want)
			}
		})
	}
}
