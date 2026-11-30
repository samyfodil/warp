package runtime

import (
	"testing"
	"time"
)

// TestRCFreeAtZero checks that an object dying by count gives its cells back at once, as CPython's
// dealloc does: the next object of its size takes the same cell, so id() repeats (CPython's output).
func TestRCFreeAtZero(t *testing.T) {
	src := `
class D:
    def m(self):
        pass
d = D()
def ids(make):
    return len({id(make(i)) for i in range(2000)}) < 50
print(ids(lambda i: [i]), ids(lambda i: {'k': i}), ids(lambda i: (i, i)),
      ids(lambda i: iter((i,))), ids(lambda i: d.m), ids(lambda i: {i}), ids(lambda i: D()))
`
	out, err, _ := runThreaded(t, src, Options{}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if want := "True True True True True True True\n"; out != want && !zzFreeQuarantine {
		t.Fatalf("output %q, want %q (CPython's)", out, want)
	}
}

// TestBirthsStayBounded checks that generation 0's list does not grow with objects that die by
// count: a loop that collects nothing keeps it near what lives.
func TestBirthsStayBounded(t *testing.T) {
	src := `
for i in range(400000):
    t = (i, i)
print("done")
`
	out, err, r := runThreaded(t, src, Options{}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if out != "done\n" {
		t.Fatalf("output %q", out)
	}
	if n := len(r.m.Births()); n > 4*minBirthsCap {
		t.Fatalf("generation 0 lists %d cells after a loop whose tuples all died by count", n)
	}
}
