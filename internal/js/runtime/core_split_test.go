package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestSplitPastDenseCeiling: a split into more pieces than a dense array holds answers Go's array
// of them (CallArrayOf), in order.
func TestSplitPastDenseCeiling(t *testing.T) {
	if testing.Short() {
		t.Skip("16M pieces")
	}
	vm := New(mem.New(5<<29, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v, err := vm.EvalScript(`var a = "ab".repeat((1 << 23) + 1).split(""); [a.length, a[0], a[1], a[a.length - 1], a[1 << 24], Array.isArray(a)].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := vm.ToString(v), "16777218,a,b,b,a,true"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// TestReplaceAllPastChunk: replaceAll's function answers for more matches than one chunk of them
// holds (collectChunk), and each lands at its own match, in order.
func TestReplaceAllPastChunk(t *testing.T) {
	if testing.Short() {
		t.Skip("1M calls")
	}
	vm := New(mem.New(1<<30, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v, err := vm.EvalScript(`var n = (1 << 20) + 3, s = "a".repeat(n).replaceAll("a", (m, p) => p % 7 == 0 ? "é" : "" + (p & 1));
		var want = ""; for (var i = n - 9; i < n; i++) want += i % 7 == 0 ? "é" : "" + (i & 1);
		[s.length, s.slice(0, 9), s.slice(-9) == want].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := vm.ToString(v), "1048579,é101010é0,true"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// TestReplacePastMaxBytes: a replacement past the longest string's bytes is fine while its units are
// within it, and a RangeError past them.
func TestReplacePastMaxBytes(t *testing.T) {
	if testing.Short() {
		t.Skip("1G string")
	}
	vm := New(mem.New(3<<29, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v, err := vm.EvalScript(`var r = "é".repeat(1 << 27), s = "xaxax".replaceAll("a", r), out = [s.length, s.slice(0, 3), s.slice(-3), s.charAt((1 << 27) + 1)];
		s = null;
		try { "aaaaa".replaceAll("a", r) } catch (e) { out.push(e.name) }
		out.join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := vm.ToString(v), "268435459,xéé,ééx,x,RangeError"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
