package runtime

import "testing"

// Regression: flattening a rope that contains an already-flattened interior cons node must not
// dereference the ConsFlattened(=0) sentinel. Build a long sub-string (a cons), read it (flattens in
// place), concatenate it into a bigger rope and read that.
func TestConsFlattenedInteriorNode(t *testing.T) {
	src := `
		var sub = "";
		for (var i = 0; i < 20; i++) sub += "abcdefghij"; // 200 bytes → cons
		var subLen = sub.length;                          // read → flattens sub in place
		var big = "PREFIX-" + sub + "-MIDDLE-" + sub + "-SUFFIX"; // sub is now a flattened interior cons
		big.length + (big.charCodeAt(0) === 80 ? 0 : 100000); // read big → flattens the outer rope
	`
	got, err := runGC(t, 1<<22, false, src) // no GC: this is a pure flatten-logic bug
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	want := float64(len("PREFIX-") + 200 + len("-MIDDLE-") + 200 + len("-SUFFIX"))
	if got != want {
		t.Fatalf("got %v want %v", got, want)
	}
}
