package runtime

import "testing"

// TestArrayIndexThroughProxyPrototype regresses chainHasIndexed (internal/js/runtime/stdlib_methods.go): a
// Proxy on an array's prototype chain owns no entries, so scanning it found no index entries and
// licensed the dense short-circuit, skipping the proxy's `get`/`set` traps
// (OrdinarySetWithOwnDescriptor step 2.b delegates to parent.[[Set]] with the original receiver).
// The control is the plain-accessor prototype, which must keep working.
func TestArrayIndexThroughProxyPrototype(t *testing.T) {
	const handler = `var log = [];
		var proxy = new Proxy({}, {
			get(t, p, r){ log.push("get:" + String(p)); return "G"; },
			set(t, p, v, r){ log.push("set:" + String(p) + "=" + v + ":recv=" + (r === a)); return true; },
		});
		var a = [];
		Object.setPrototypeOf(a, proxy);`

	t.Run("read past length hits the get trap", func(t *testing.T) {
		got := runWithBuiltins(t, handler+`var read = a[3];`, `read + "|" + log.join(",")`)
		if want := "G|get:3"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("store of an absent index hits the set trap", func(t *testing.T) {
		got := runWithBuiltins(t, handler+`a[0] = 1;`,
			`log.join(",") + "|own=" + Object.getOwnPropertyNames(a).join("+") + "|len=" + a.length`)
		// The trap reports success and no own element is created, so length stays 0.
		if want := "set:0=1:recv=true|own=length|len=0"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("control: a plain accessor prototype still works", func(t *testing.T) {
		got := runWithBuiltins(t, `var log = [];
			var proto = {};
			Object.defineProperty(proto, "0", { get(){ return "P"; }, set(v){ log.push("set:" + v); } });
			var a = [];
			Object.setPrototypeOf(a, proto);
			a[0] = 7;
			var read = a[0];`, `read + "|" + log.join(",") + "|len=" + a.length`)
		if want := "P|set:7|len=0"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("control: an ordinary array is untouched", func(t *testing.T) {
		got := runWithBuiltins(t, `var a = [1,2,3]; a[3] = 4; a[9] = 9;`,
			`a.length + "|" + a[3] + "|" + a[9] + "|" + a[5]`)
		if want := "10|4|9|undefined"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}
