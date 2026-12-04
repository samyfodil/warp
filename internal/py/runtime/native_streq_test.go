//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestPyStrEqTemplate: == and != of two strs run natively to what the interpreter's step writes, the
// same cell or the same length and bytes equal, whatever the length beside the 8-byte words the
// template compares; a str beside another kind answers by identity (pyIdentityEq), and the null ref
// hands off with nothing written.
func TestPyStrEqTemplate(t *testing.T) {
	r := newOpsRuntime(t)
	texts := []string{"", "a", "b", "ab", "abcdefg", "abcdefh", "abcdefgh", "abcdefgi", "abcdefghi", "abcdefghj",
		"Xbcdefghi", "abcdefghijklmnopq", "abcdefghijklmnopr", "abcdefghiJklmnopq", "é", "é"}
	var strs []Value
	for _, s := range texts {
		v, err := r.newStr(s)
		if err != nil {
			t.Fatal(err)
		}
		w, err := r.newStr(strings.Clone(s))
		if err != nil {
			t.Fatal(err)
		}
		strs = append(strs, v, w)
	}
	arena := r.m.Bytes()
	window := make([]byte, 16*4)
	old := Int(99)
	for _, op := range []bytecode.Op{bytecode.OpPyEq, bytecode.OpPyNe} {
		for i, x := range strs {
			for j, y := range strs {
				want, err := r.compare(op, x, y)
				if err != nil {
					t.Fatal(err)
				}
				var deaths []uint16
				if (i+j)%2 == 1 {
					deaths = []uint16{3}
				}
				slotBytes(window, 1, old)
				slotBytes(window, 2, x)
				slotBytes(window, 3, y)
				got := runTemplate(t, op, 1, 2, 3, deaths, window, arena)
				if got != 1 || slotOf(window, 1) != Bool(want) {
					t.Errorf("%v %q %q: exit %d, slot %#x, want %v", op, r.m.ReadString(mem.Ref(x.Payload)), r.m.ReadString(mem.Ref(y.Payload)),
						got, slotOf(window, 1), want)
				}
				if deaths != nil && slotOf(window, 3) != (Value{}) {
					t.Errorf("%v: dying operand left %#x", op, slotOf(window, 3))
				}
			}
		}
		for _, pair := range [][2]Value{{strs[2], Int(1)}, {None, strs[2]}, {strs[2], Float(1)}} {
			want, err := r.compare(op, pair[0], pair[1])
			if err != nil {
				t.Fatal(err)
			}
			slotBytes(window, 1, old)
			slotBytes(window, 2, pair[0])
			slotBytes(window, 3, pair[1])
			if got := runTemplate(t, op, 1, 2, 3, nil, window, arena); got != 1 || slotOf(window, 1) != Bool(want) {
				t.Errorf("%v %#x %#x: exit %d, slot %#x, want %v", op, pair[0], pair[1], got, slotOf(window, 1), want)
			}
		}
		for _, pair := range [][2]Value{{{Kind: value.KindString, Payload: 0}, strs[2]}, {strs[2], {Kind: value.KindString, Payload: 0}}} {
			slotBytes(window, 1, old)
			slotBytes(window, 2, pair[0])
			slotBytes(window, 3, pair[1])
			if got := runTemplate(t, op, 1, 2, 3, nil, window, arena); got != 0 || slotOf(window, 1) != old {
				t.Errorf("%v %#x %#x: exit %d, slot %#x: want a handoff", op, pair[0], pair[1], got, slotOf(window, 1))
			}
		}
	}
}

// TestPyContainsStrTemplate: a str in a str runs natively to whether the interpreter finds it, at
// either end, in the middle, past a false start or not at all; another container or item and the null
// ref hand off with nothing written.
func TestPyContainsStrTemplate(t *testing.T) {
	r := newOpsRuntime(t)
	var strs []Value
	for _, s := range []string{"", "a", "b", "ab", "ba", "aab", "abab", "aaab", "abcabd", "xabcabdx", "é", "\u0301",
		"e\u0301", "abcdefghijklmnopq"} {
		v, err := r.newStr(s)
		if err != nil {
			t.Fatal(err)
		}
		strs = append(strs, v)
	}
	list, err := r.newList([]Value{strs[1]})
	if err != nil {
		t.Fatal(err)
	}
	arena := r.m.Bytes()
	window := make([]byte, 16*4)
	old := Int(99)
	for i, x := range strs {
		for j, y := range strs {
			want, err := r.contains(x, y)
			if err != nil {
				t.Fatal(err)
			}
			var deaths []uint16
			if (i+j)%2 == 1 {
				deaths = []uint16{2}
			}
			slotBytes(window, 1, old)
			slotBytes(window, 2, x)
			slotBytes(window, 3, y)
			got := runTemplate(t, bytecode.OpPyContains, 1, 2, 3, deaths, window, arena)
			if got != 1 || slotOf(window, 1) != Bool(want) {
				t.Errorf("%q in %q: exit %d, slot %#x, want %v", r.m.ReadString(mem.Ref(x.Payload)), r.m.ReadString(mem.Ref(y.Payload)),
					got, slotOf(window, 1), want)
			}
			if deaths != nil && slotOf(window, 2) != (Value{}) {
				t.Errorf("dying operand left %#x", slotOf(window, 2))
			}
		}
	}
	for _, pair := range [][2]Value{{strs[1], list}, {Int(1), strs[1]}, {None, strs[1]},
		{{Kind: value.KindString, Payload: 0}, strs[1]}, {strs[1], {Kind: value.KindString, Payload: 0}}} {
		slotBytes(window, 1, old)
		slotBytes(window, 2, pair[0])
		slotBytes(window, 3, pair[1])
		if got := runTemplate(t, bytecode.OpPyContains, 1, 2, 3, nil, window, arena); got != 0 || slotOf(window, 1) != old {
			t.Errorf("%#x in %#x: exit %d, slot %#x: want a handoff", pair[0], pair[1], got, slotOf(window, 1))
		}
	}
}

// TestNativeStrEq: a loop comparing strs and finding strs in strs runs its ==, != and in natively,
// printing what the interpreter prints.
func TestNativeStrEq(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
def count(n):
    words = ["alpha", "beta", "gamma", "alphabetical", "alphabeticak", "", "b"]
    probe = "".join(["alpha", "betical"])
    eq = ne = 0
    for i in range(n):
        w = words[i % 7]
        if w == probe:
            eq += 1
        if w != "beta":
            ne += 1
        if w == "":
            eq += 100
        if "ph" in w:
            ne += 1000
        if w not in probe:
            eq += 10000
    return eq, ne

print(count(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "PYEQ") || strings.Contains(key, "PYNE") || strings.Contains(key, "PYCONTAINS") {
			left += c
		}
	}
	if left > n/100 {
		t.Fatalf("%d handoffs of str ==, != and in for %d iterations: %v", left, n, st.OpHandoffs)
	}
}
