package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// TestCountedMatchesKindList: counted, which reads model.CountedLow and model.CountedHigh, answers for
// every kind what the list of counted kinds says, and never for a payload of 0.
func TestCountedMatchesKindList(t *testing.T) {
	want := map[uint64]bool{}
	for _, k := range []uint64{value.KindFunction, value.KindObject, value.KindBox,
		model.KList, model.KDict, model.KObj, model.KClass, model.KExc, model.KSet, model.KFrozenSet, model.KGen,
		model.KCoro, model.KAsyncGen, model.KModule, model.KByteArray, model.KProxy,
		model.KTuple, model.KIter, model.KRange, model.KComplex, model.KAlias, model.KUnion, model.KMeth, model.KSuper,
		model.KDesc, model.KPartial, model.KCached, model.KCmpKey, model.KGetter, model.KSlice, model.KDictView,
		model.KWeakRef, model.KLock, model.KRLock, model.KAGenAwait, model.KMemView} {
		want[k] = true
	}
	for k := uint64(0); k < 512; k++ {
		if c, ok := counted(Value{Kind: k, Payload: 7}); ok != want[k] || ok && c != 7 {
			t.Errorf("counted(kind %#x, 7) = %d, %v; want counted %v", k, c, ok, want[k])
		}
		if _, ok := counted(Value{Kind: k, Payload: 0}); ok {
			t.Errorf("counted(kind %#x, 0) is counted", k)
		}
	}
}
