package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TestRegExpCompilesAtFirstSearch checks that a RegExp's matcher is compiled when a search first
// needs it, not when the RegExp is made, while an invalid pattern still throws when it is made, and
// that RegExps whose patterns compile alike share it.
func TestRegExpCompilesAtFirstSearch(t *testing.T) {
	vm := kbuildVM(t)
	coreEval(t, vm, `var a = /x{0,1000}y|zz/; var b = new RegExp("x{0,1000}y|zz", "g"); var c = /q+/`)
	slotOf := func(name string) uint32 {
		t.Helper()
		cell, ok := vm.regExpInternal(coreEval(t, vm, name))
		if !ok {
			t.Fatalf("%s is not a RegExp", name)
		}
		return vm.readU32(cell, value.ReProgOff)
	}
	sa, sb, sc := slotOf("a"), slotOf("b"), slotOf("c")
	if sa == 0 || sa != sb || sc == sa {
		t.Fatalf("slots a %d b %d c %d: want a and b to share one, c its own", sa, sb, sc)
	}
	for _, s := range []uint32{sa, sc} {
		if vm.reProgs[s-1].prog != nil {
			t.Fatalf("slot %d was compiled before any search", s)
		}
	}
	if got := coreEval(t, vm, `a.test("xxy") && b.test("zz")`); got != value.True {
		t.Fatalf("search = %v, want true", got)
	}
	if vm.reProgs[sa-1].prog == nil || vm.reProgs[sc-1].prog != nil {
		t.Fatalf("after searching a and b: a compiled %v, c compiled %v; want true, false", vm.reProgs[sa-1].prog != nil, vm.reProgs[sc-1].prog != nil)
	}
	if got := vm.strContentBE(coreEval(t, vm, `try { new RegExp("a(") ; "made" } catch (e) { e.name }`).Ref()); got != "SyntaxError" {
		t.Fatalf("an invalid pattern gave %v, want a SyntaxError when made", got)
	}
}
