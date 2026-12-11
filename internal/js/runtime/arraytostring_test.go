package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestArrayToStringInline: where V8 converts an Array to a primitive inline, its Array.toString and
// Array.join frames are not on the stack; where a builtin V8 writes in C++ converts it, or the hint
// is number, they are. The want is node 26's output (testdata/array_tostring_inline.js).
//
// Ablate: make inlineJoinable answer false (every hidden row shows both frames); drop the latch in
// setEntryValue (join reassigned stays hidden); latch an index key too (O.p index shows them).
func TestArrayToStringInline(t *testing.T) { checkNodeFixture(t, "array_tostring_inline") }

const arrayFrameProbe = `(() => { const bad = { toString() { throw new Error('x'); } };
	try { '' + [bad]; return 'none'; } catch (e) { return e.stack.includes('Array.toString') ? 'VISIBLE' : 'hidden'; } })()`

// TestArrayToStringCell: the realm's array ToString cell, against node 26. Any named write to the
// realm's %Array.prototype% or %Object.prototype% -- an add, a reassignment of the same value, a
// delete, a redefinition, an accessor, a symbol key -- and making either non-extensible or giving
// %Array.prototype% a new prototype ends the inline conversion for good; an index write does not.
func TestArrayToStringCell(t *testing.T) {
	for _, c := range []struct{ patch, want string }{
		{"", "hidden"},
		{"Array.prototype.foo = 1", "VISIBLE"},
		{"Array.prototype.foo = 1; delete Array.prototype.foo", "VISIBLE"},
		{"Object.prototype.foo = 1", "VISIBLE"},
		{"Array.prototype[Symbol.for('x')] = 1", "VISIBLE"},
		{"Object.prototype[Symbol.toPrimitive] = undefined", "VISIBLE"},
		{"Object.prototype[5] = 1", "hidden"},
		{"Array.prototype[0] = 1", "hidden"},
		{"Array.prototype.length = 0", "hidden"},
		{"Object.preventExtensions(Array.prototype)", "VISIBLE"},
		{"Object.preventExtensions(Object.prototype)", "VISIBLE"},
		{"Object.defineProperty(Array.prototype, 'join', { enumerable: true })", "VISIBLE"},
		{"Object.setPrototypeOf(Array.prototype, Object.create(Object.prototype))", "VISIBLE"},
		{"Array.prototype.join = Array.prototype.join", "VISIBLE"},
		{"Object.defineProperty(Object.prototype, 'x', { get() {} })", "VISIBLE"},
		{"Object.freeze(Object.prototype)", "VISIBLE"},
		{"Object.seal(Array.prototype)", "VISIBLE"},
		{"Object.prototype.toString = Object.prototype.toString", "VISIBLE"},
		{"Object.setPrototypeOf(Object.prototype, null)", "hidden"},
		{"Reflect.set(Array.prototype, 'join', Array.prototype.join)", "VISIBLE"},
		{"delete Array.prototype[Symbol.unscopables]", "VISIBLE"},
	} {
		for _, opts := range [][]Option{nil, {WithNative()}} {
			v := New(mem.New(8<<20, 1<<17), opts...)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got := evalHere(t, v, c.patch+";\n"+arrayFrameProbe)
			if g := v.toString(got); g != c.want {
				t.Errorf("native %v, %q: got %s, want %s", opts != nil, c.patch, g, c.want)
			}
		}
	}
}

// TestArrayToStringCellPerRealm: each realm has its own cell, as each V8 native context has, and an
// Array converts inline only in its own realm (node 26: vm.runInContext).
func TestArrayToStringCellPerRealm(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithNative()}} {
		v := New(mem.New(8<<20, 1<<17), opts...)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		other, err := v.CreateRealm()
		if err != nil {
			t.Fatal(err)
		}
		evalThere(t, v, other.Ref(), "Array.prototype.foo = 1")
		if g := v.toString(evalHere(t, v, arrayFrameProbe)); g != "hidden" {
			t.Errorf("native %v: another realm's patch ended this one's inline conversion: %s", opts != nil, g)
		}
		if g := v.toString(evalThere(t, v, other.Ref(), arrayFrameProbe)); g != "VISIBLE" {
			t.Errorf("native %v: the patched realm still converts inline: %s", opts != nil, g)
		}
		fresh, err := v.CreateRealm()
		if err != nil {
			t.Fatal(err)
		}
		theirs := evalThere(t, v, fresh.Ref(), "[{ toString() { throw new Error('x'); } }]")
		if err := v.DefineGlobal("theirs", theirs); err != nil {
			t.Fatal(err)
		}
		probe := `(() => { try { '' + theirs; return 'none'; } catch (e) { return e.stack.includes('Array.toString') ? 'VISIBLE' : 'hidden'; } })()`
		if g := v.toString(evalHere(t, v, probe)); g != "VISIBLE" {
			t.Errorf("native %v: another realm's array converted inline here: %s", opts != nil, g)
		}
	}
}
