package runtime

import "testing"

// TestObjectProtoNamedIndexIsSeen pins the arm of chainHasIndexed that reads
// value.ObjHasIndexedEntry instead of scanning every entry of every prototype.
//
// The distinction that makes this its own test: an index defined on ARRAY.prototype lands in that
// object's ELEMENT VECTOR and is caught by the dense-element arm (which
// TestArrayMutatorsHonourInheritedIndex already covers). An index on the non-array OBJECT.prototype
// is a NAMED ENTRY, and that is the only arm the bit replaced. If any route that creates a named
// indexed entry fails to set the bit at objHashAfterAppend, the walk would report "no inherited
// index" and a store would wrongly create an own element -- the one unsound direction. So this
// exercises BOTH creation routes: plain assignment and defineProperty.
//
// The bit is set-only and never cleared on delete, so the reverse error (a stale bit) merely takes
// the slow OrdinarySet path and cannot change a result.
//
// Every row bracketed so Object.prototype -- realm-global state -- comes back clean, and checked on
// all three tiers.
func TestObjectProtoNamedIndexIsSeen(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// Plain assignment creates the named entry. An inherited WRITABLE data property shadows onto
		// the receiver, so the array gets its own 0 and reads back 1.
		{"assign_writable_shadows",
			`Object.prototype[0] = "P"; var a = []; a[0] = 1; var r = a[0] + ":" + a.length + ":" + a.hasOwnProperty(0); delete Object.prototype[0]; r`,
			"1:1:true"},
		// defineProperty, NON-writable: OrdinarySet must REJECT the write. Sloppy mode makes that a
		// silent no-op, so the array gains no own index and still reads the inherited "P".
		{"defineprop_nonwritable_rejects",
			`Object.defineProperty(Object.prototype, "0", {value: "P", writable: false, configurable: true}); var a = []; a[0] = 1; var r = a[0] + ":" + a.length + ":" + a.hasOwnProperty(0); delete Object.prototype[0]; r`,
			"P:0:false"},
		// An inherited SETTER must RUN, with this = the array, and must not create an own index.
		{"defineprop_setter_runs",
			`var seen = "no"; Object.defineProperty(Object.prototype, "0", {set: function(v){ seen = "got" + v; }, configurable: true}); var a = []; a[0] = 7; var r = seen + ":" + a.length + ":" + a.hasOwnProperty(0); delete Object.prototype[0]; r`,
			"got7:0:false"},
		// Same, reached through a GROWING store at a nonzero index -- the length-extending path.
		{"nonwritable_at_index_2",
			`Object.defineProperty(Object.prototype, "2", {value: "P", writable: false, configurable: true}); var a = [0,1]; a[2] = 9; var r = a[2] + ":" + a.length; delete Object.prototype[2]; r`,
			"P:2"},
		// And through push, which routes its element store the same way.
		{"push_sees_nonwritable",
			`Object.defineProperty(Object.prototype, "0", {value: "P", writable: false, configurable: true}); var a = [], r; try { a.push(1); r = "pushed:" + a.length + ":" + a[0]; } catch (e) { r = e.constructor.name; } delete Object.prototype[0]; r`,
			"TypeError"},
		// Control: a clean chain must still take the fast path and behave normally.
		{"clean_chain_control",
			`var a = []; for (var j = 0; j < 4; j = j + 1) { a[j] = j + 1; } a[0] + ":" + a[3] + ":" + a.length`,
			"1:4:4"},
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
