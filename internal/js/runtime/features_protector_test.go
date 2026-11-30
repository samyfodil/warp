package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestDisabledFeaturesKeepProtectors: a VM made without features (node's set deletes Promise.allKeyed,
// Map.prototype.getOrInsert and the ArrayBuffer.prototype.immutable accessor, whose getter has a
// kernel, among others) arms its protectors on the realm that is left: the
// promise protector holds in every realm, the for-of latches are clear and the Map for-of block is
// armed, and the features are gone.
func TestDisabledFeaturesKeepProtectors(t *testing.T) {
	var off Feature
	for f := range featureProps {
		off |= f
	}
	v := New(mem.New(1<<24, 1<<18), WithoutFeatures(off|FeatureIntlLocaleInfoFunctions))
	if err := v.LoadProgram(compileProgram(t, `typeof Promise.allKeyed + typeof Map.prototype.getOrInsert + typeof Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, 'immutable')`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.toString(got); s != "undefinedundefinedundefined" {
		t.Fatalf("the disabled features are still there: %s", s)
	}
	if _, err := v.CreateRealm(); err != nil {
		t.Fatal(err)
	}
	for i, w := range v.promiseWatches {
		if w.tripped {
			t.Fatalf("realm %d's promise protector tripped", i)
		}
	}
	if p := v.mem.ReadUint32(mem.HdrPromiseProto); p == 0 || p != v.promiseProto {
		t.Fatalf("HdrPromiseProto %d, %%Promise.prototype%% %d", p, v.promiseProto)
	}
	if v.forOfProtoPatched || v.forOfMapProtoPatched {
		t.Fatalf("for-of latches set: array %v, map %v", v.forOfProtoPatched, v.forOfMapProtoPatched)
	}
	if v.forOfMapProbes[0] == 0 || v.forOfMapProbes[1] == 0 {
		t.Fatal("the Map for-of block is not armed")
	}
}
