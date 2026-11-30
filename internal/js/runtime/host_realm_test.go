package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A host function carries the realm it was made in (value.FuncFlagRealmShift): with a second realm
// in the VM, calling one of the running realm's builtins needs no realm switch, and calling the other
// realm's still runs in that realm, its result made from that realm's intrinsics.
//
// Ablate: make sameRealmHost return false; the first check fails.
func TestHostRealmStamp(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	of1, err := v.GetProperty(v.GlobalThis(), "Array")
	if err != nil {
		t.Fatal(err)
	}
	if of1, err = v.GetProperty(of1, "of"); err != nil {
		t.Fatal(err)
	}
	g2, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	array2, err := v.GetProperty(g2, "Array")
	if err != nil {
		t.Fatal(err)
	}
	of2, err := v.GetProperty(array2, "of")
	if err != nil {
		t.Fatal(err)
	}
	if v.realmsByGlobal == nil {
		t.Fatal("no second realm registered")
	}
	if !v.sameRealmHost(of1) {
		t.Fatal("the running realm's Array.of is not known as a same-realm host function")
	}
	if saved, swapped := v.calleeRealmSwitch(of1); swapped || saved != nil {
		t.Fatal("calling the running realm's Array.of switched realms")
	}
	if v.sameRealmHost(of2) {
		t.Fatal("the second realm's Array.of passes for a same-realm host function")
	}
	r, err := v.Call(of2, array2, []value.Value{value.Number(1)})
	if err != nil {
		t.Fatal(err)
	}
	proto2, err := v.GetProperty(array2, "prototype")
	if err != nil {
		t.Fatal(err)
	}
	if got := v.readU32(r.Ref(), value.ObjProtoOff); got != proto2.Ref() {
		t.Fatalf("the second realm's Array.of made an array with [[Prototype]] %d, want that realm's %d", got, proto2.Ref())
	}
}
