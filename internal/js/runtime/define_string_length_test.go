package runtime

import "testing"

// TestDefineStringWrapperLength: a String exotic object's "length" is a non-configurable,
// non-writable own property to [[DefineOwnProperty]] too, not an absent key to add a second entry for.
func TestDefineStringWrapperLength(t *testing.T) {
	const prelude = `const s = new String("ab");
		const names = () => Object.getOwnPropertyNames(s).join() + " " + s.length;
		const def = d => Reflect.defineProperty(s, "length", d) + " " + names();
		`
	for _, c := range []struct{ name, src, want string }{
		{"new value", `def({value: 9})`, "false 0,1,length 2"},
		{"writable", `def({writable: true})`, "false 0,1,length 2"},
		{"enumerable", `def({enumerable: true})`, "false 0,1,length 2"},
		{"configurable", `def({configurable: true})`, "false 0,1,length 2"},
		{"accessor", `def({get() { return 1 }})`, "false 0,1,length 2"},
		{"same attributes", `def({value: 2, writable: false, enumerable: false, configurable: false})`, "true 0,1,length 2"},
		{"empty", `def({})`, "true 0,1,length 2"},
		{"defineProperty throws", `let r; try { Object.defineProperty(s, "length", {value: 9}) } catch (e) { r = e.message } r + "; " + names()`,
			"Cannot redefine property: length; 0,1,length 2"},
		{"defineProperties same value", `Object.defineProperties(s, {length: {value: 2}}); names()`, "0,1,length 2"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, prelude+c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
