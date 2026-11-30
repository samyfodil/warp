package runtime

import "testing"

// A stack trace's arrays are built as CreateArrayFromList builds them: an index on Object.prototype,
// non-writable or a setter, is never consulted. Built with [[Set]], a non-writable inherited 0 made
// every Error throw a TypeError while capturing its stack, whose own capture threw again, until the
// arena was gone; a setter ran on the engine's internal array.
func TestTraceIgnoresInheritedIndex(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"nonwritable",
			`Object.defineProperty(Object.prototype, "0", {value: "P", writable: false, configurable: true}); var r; try { throw new TypeError("x"); } catch (e) { r = e.message + ":" + typeof e.stack; } var o = {}; Error.captureStackTrace(o); delete Object.prototype[0]; r + ":" + typeof o.stack`,
			"x:string:string"},
		{"setter",
			`var hits = 0; Object.defineProperty(Object.prototype, "0", {set: function () { hits++; }, configurable: true}); var e = new Error("y"); e.stack; var o = {}; Error.captureStackTrace(o); o.stack; delete Object.prototype[0]; hits`,
			"0"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
