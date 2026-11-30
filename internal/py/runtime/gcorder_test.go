package runtime

import "testing"

// TestGetObjectsOrder: gc.get_objects lists generation 0 as CPython links it, in the order its
// objects were made, whichever tier made them and wherever they landed in the heap; an object made in
// a dead one's cell is listed where it was made.
func TestGetObjectsOrder(t *testing.T) {
	const src = `
import gc
def mine():
    return [o[0] for o in gc.get_objects(0) if type(o) is tuple and len(o) == 1 and type(o[0]) is int]
gc.collect()
xs = [(i,) for i in range(200)]
print(mine() == list(range(200)))
del xs[50]
xs.append((len(xs) + 801,))
print(mine()[-3:])
`
	for _, native := range []bool{false, true} {
		got, _ := runNativeTier(t, src, native)
		if want := "True\n[198, 199, 1000]\n"; got != want {
			t.Errorf("native %v: %q, want %q", native, got, want)
		}
	}
}
