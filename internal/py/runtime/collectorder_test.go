package runtime

import (
	"testing"
	"time"
)

// A full collection that starts while the zero table has entries lets them die by count first, in
// the order their counts reached zero, as CPython's decrefs would have freed them before any
// collection: the collector must not take them as garbage and finalize them in heap order. Each
// clear lets go of the last item first; one list's items were made in that order, the other's in
// the opposite one, so heap order is wrong for one of them (math.prod's flaky order under gcstress).
func TestFullCollectionKeepsCountOrder(t *testing.T) {
	const src = `
class D:
    def __init__(self, tag):
        self.tag = tag

    def __del__(self):
        print('del', self.tag)


l = [D('b1'), D('a1')]
l.clear()
l = [None, None]
l[1] = D('a2')
l[0] = D('b2')
l.clear()
print('end')
`
	zzRCCheck = func(r *Runtime) {
		if len(r.zero) > r.zeroKept {
			r.collectGen(2)
		}
	}
	defer func() { zzRCCheck = nil }()
	out, err, _ := runThreaded(t, src, Options{}, time.Minute)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := "del a1\ndel b1\ndel a2\ndel b2\nend\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}
