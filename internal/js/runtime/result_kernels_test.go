package runtime

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestResultObjects: the objects setFromBase64 and setFromHex ({read, written}),
// Object.getOwnPropertyDescriptor, Object.values and Object.entries make, warmed so machine code
// calls the kernels, and the ones Go makes (a generator's results, Object.getOwnPropertyDescriptors),
// are CreateDataProperty's (a setter on Object.prototype does not run), of %Object.prototype%, their keys
// in order and writable, enumerable and configurable, and take more keys; descriptors of data and
// accessor properties, frozen, deleted and symbol-keyed ones, with shapes off and on; and the objects
// Object.preventExtensions, seal and freeze lock, written to after, watched prototypes among them;
// own keys of every kind of object, and Reflect.preventExtensions; Symbol.for and keyFor over a
// registry past its direct block; and the functions Function.prototype.bind makes. The wants are what node v26.0.0
// prints for the same scripts.
func TestResultObjects(t *testing.T) {
	var cases []tierStringCase
	for _, name := range []string{"rw", "gopd", "refl", "go", "values", "lock", "keys", "symfor", "bind", "iter"} {
		src, err := os.ReadFile("testdata/result_" + name + ".js")
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile("testdata/result_" + name + "_node.txt")
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, tierStringCase{name, string(src), strings.TrimSpace(string(want))})
	}
	for _, shapes := range []bool{false, true} {
		restore := SetShapesForTest(shapes)
		for _, c := range cases {
			c.name = fmt.Sprintf("%s shapes %v", c.name, shapes)
			runTierStringCases(t, []tierStringCase{c})
		}
		restore()
	}
}

// TestResultLayoutsPublished: the realm publishes each layout's keys and the shape its keys'
// appends reach, which the VM's own objects of the layout take; with shapes off, none.
func TestResultLayoutsPublished(t *testing.T) {
	for _, shapes := range []bool{false, true} {
		restore := SetShapesForTest(shapes)
		vm := New(mem.New(1<<24, 1<<18))
		restore()
		if err := vm.LoadProgram(compileProgram(t, `0`)); err != nil {
			t.Fatal(err)
		}
		if err := vm.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		for l, keys := range value.ResultKeys {
			at := int(value.ResultSlot(l)) * 4
			vals := make([]value.Value, len(keys))
			for i := range vals {
				vals[i] = value.Undefined
			}
			obj, err := vm.newResult(l, vals...)
			if err != nil {
				t.Fatal(err)
			}
			s := vm.readU32(vm.realmProtoMirrorRef, at)
			if (s != 0) != shapes || s != vm.heap.Shape(obj.Ref()) {
				t.Fatalf("shapes %v layout %d: published shape %d, the object's %d", shapes, l, s, vm.heap.Shape(obj.Ref()))
			}
			for i, k := range keys {
				if got := vm.keyName(vm.readU32(vm.realmProtoMirrorRef, at+4+4*i)); got != k {
					t.Fatalf("layout %d key %d: %q", l, i, got)
				}
			}
		}
	}
}

// TestBindRawValues: bind of a value that is not a function throws, even when its payload is a
// function's ref; a length held as a Smi is that Number; a name that is not a string, its payload a
// string's ref, is no name.
func TestBindRawValues(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<18), WithShapes())
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	f, err := vm.EvalScript("(function f(a, b) {})")
	if err != nil {
		t.Fatal(err)
	}
	bind, err := vm.EvalScript("Function.prototype.bind")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []uint64{value.KindNumber, value.KindString, value.KindObject, value.KindSymbol} {
		v, err := vm.Call(bind, value.Value{Kind: kind, Payload: f.Payload}, nil)
		if _, ok := err.(*ThrownError); !ok {
			t.Errorf("kind %d: bind answered %v, %v; want a TypeError", kind, v, err)
		}
	}
	if err := vm.defineOwnProp(f.Ref(), vm.lengthKeyRef(), value.Value{Kind: value.KindSmi, Payload: 5}, value.PropConfigurable); err != nil {
		t.Fatal(err)
	}
	h, err := vm.EvalScript("(function h(a, b) {})")
	if err != nil {
		t.Fatal(err)
	}
	str, err := vm.AllocString("zz")
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.defineOwnProp(h.Ref(), vm.nameKeyRef(), value.Value{Kind: value.KindNumber, Payload: str.Payload}, value.PropConfigurable); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		fn     value.Value
		length float64
		name   string
	}{{f, 4, "bound f"}, {h, 1, "bound "}} {
		g, err := vm.Call(bind, c.fn, []value.Value{value.Undefined, value.Number(1)})
		if err != nil {
			t.Fatal(err)
		}
		length, _ := vm.getMember(g.Ref(), "length")
		name, _ := vm.getMember(g.Ref(), "name")
		if length.Number() != c.length || vm.toString(name) != c.name {
			t.Errorf("bound function: length %v, name %q; want %v and %q", length.Number(), vm.toString(name), c.length, c.name)
		}
	}
}

// TestDescriptorOfPrivateSymbol: Object.getOwnPropertyDescriptor and Reflect's of a plain object by
// a private symbol describe its element.
func TestDescriptorOfPrivateSymbol(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<18), WithShapes())
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	sym, err := vm.NewPrivateSymbol("p")
	if err != nil {
		t.Fatal(err)
	}
	o, err := vm.EvalScript("({a: 1})")
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.privateSymPut(o, sym, value.Number(42)); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"Object.getOwnPropertyDescriptor", "Reflect.getOwnPropertyDescriptor"} {
		fn, err := vm.EvalScript(src)
		if err != nil {
			t.Fatal(err)
		}
		d, err := vm.Call(fn, value.Undefined, []value.Value{o, sym})
		if err != nil {
			t.Fatal(err)
		}
		if !d.IsObjectLike() {
			t.Errorf("%s(o, private symbol) = %v, want its element's descriptor", src, d)
			continue
		}
		if v, _ := vm.getMember(d.Ref(), "value"); !v.IsNumber() || v.Number() != 42 {
			t.Errorf("%s(o, private symbol).value = %v, want 42", src, v)
		}
	}
}
