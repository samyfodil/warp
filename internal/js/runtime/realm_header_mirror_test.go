package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The arena-header intrinsic mirrors (mem.HdrObjectProto / HdrArrayProto / HdrFunctionProto /
// HdrGlobalThis*) are the only copy the lowered tiers read when an inline bump-allocation stamps a
// fresh object's [[Prototype]]. loadRealm republishes them so a second realm does not leave them
// pointing at its own intrinsics.
func TestRealmHeaderMirrorsFollowTheActiveRealm(t *testing.T) {
	v, other := newRealmVM(t)
	otherArrayProto := evalThere(t, v, other.Ref(), "Array.prototype")
	if otherArrayProto.Ref() == v.arrayProto {
		t.Fatal("the two realms share Array.prototype — the test cannot discriminate")
	}
	for _, c := range []struct {
		name string
		off  int
		want uint32
	}{
		{"HdrObjectProto", mem.HdrObjectProto, v.objectProto},
		{"HdrArrayProto", mem.HdrArrayProto, v.arrayProto},
		{"HdrFunctionProto", mem.HdrFunctionProto, v.funcProto},
	} {
		if got := uint32(v.mem.ReadUint64(mem.Ref(c.off))); got != c.want {
			t.Errorf("%s = %d after CreateRealm, want the ACTIVE realm's %d", c.name, got, c.want)
		}
	}
}

// Observable consequence on every tier: an array/object literal born after a second realm exists
// inherits the RUNNING realm's prototypes, so its builtins (and the callbacks they invoke) see the
// running realm's globals, including script-level let/const. Otherwise `[1,2,3].filter` resolves to
// the other realm's filter and 10.3.1's callee-realm swap activates the other realm's lexical record.
func TestLiteralsKeepRunningRealmPrototypesAcrossTiers(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"array literal proto is the running realm's", `
			var sr = new ShadowRealm();
			Object.getPrototypeOf([1]) === Array.prototype ? 1 : 0`, value.Number(1)},
		{"object literal proto is the running realm's", `
			var sr = new ShadowRealm();
			Object.getPrototypeOf({}) === Object.prototype ? 1 : 0`, value.Number(1)},
		{"a script-level const survives a builtin callback", `
			const r = { v: 7 };
			var sr = new ShadowRealm();
			[1, 2, 3].filter(n => r.v === 7).length`, value.Number(3)},
	}
	runTierCases(t, cases)
}
