package runtime

import "testing"

// A class that names no base keeps an empty bases tuple, and its best base is object: a layout read
// of the empty Value would read a hash table at arena offset 0, the header, and its result would be
// whatever the header held (a __bases__ assignment's layout check crashed on it).
func TestBestBaseOfNoBasesIsObject(t *testing.T) {
	r := newOpsRuntime(t)
	got, err := r.bestBase(nil)
	if err != nil || got != typeValue(tyObject) {
		t.Fatalf("bestBase(()) = %v, %v; want object", got, err)
	}
}
