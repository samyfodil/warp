//go:build arm64 || amd64

package hot

import (
	"sync/atomic"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// propFeedback is a Feedback with the property reads' own entries of one function added
// (tier2.PropFeedback), from what their inline-cache entries recorded.
type propFeedback struct {
	tier2.Feedback
	fn    *tier2.Fn
	props map[int][2]int
}

func (p *propFeedback) Prop(fn *tier2.Fn, ip int) (int, int, bool) {
	if fn.Proto != p.fn.Proto {
		return 0, 0, false
	}
	e, ok := p.props[ip]
	return e[0], e[1], ok
}

// withProps is fb with the own entries the property sites of src's feedback f found their names at:
// for the GETPROP sites that read plain objects only, the inline-cache entry's last own index and,
// when it moved, the one before it (value.ICOwnIdx2Off), and none for a site whose entry filled no
// own index (a prototype's or a chain's hit, a shaped receiver's); for a SETPROP site, its last own
// index when it filled one past entry 0 (an entry that filled nothing reads as entry 0, as an append
// leaves it). fb itself when f has no such site.
func withProps(fb tier2.Feedback, src *tier2.Fn, f *baseline.Feedback) tier2.Feedback {
	if f == nil {
		return fb
	}
	props := map[int][2]int{}
	for i := range f.Sites {
		s := &f.Sites[i]
		own, own2 := int(s.IC[value.ICOwnIdxOff/4]), int(s.IC[value.ICOwnIdx2Off/4])
		switch {
		case s.Op == bytecode.OpSetProp:
			if own > 0 && own < value.DirectProps && s.IC[value.ICShape0Off/4] == 0 {
				props[int(s.PC)] = [2]int{own, -1}
			}
			continue
		case s.Op != bytecode.OpGetProp || s.Recv != baseline.RecvPlain:
			continue
		}
		if s.IC[value.ICProtoTokOff/4] != 0 || s.IC[value.ICShape0Off/4] != 0 || s.IC[value.ICChainTokOff/4] != 0 {
			if own == 0 {
				continue
			}
		}
		if own >= value.DirectProps {
			continue
		}
		if own2 == own || own2 >= value.DirectProps {
			own2 = -1
		}
		props[int(s.PC)] = [2]int{own, own2}
	}
	if len(props) == 0 {
		return fb
	}
	return &propFeedback{Feedback: fb, fn: src, props: props}
}

// fieldLoads counts the field loads (tier2.OpLoadField) compiles emitted.
var fieldLoads atomic.Uint64

// fieldStores counts the field stores (tier2.OpStoreField) compiles emitted.
var fieldStores atomic.Uint64

// FieldLoadsForTest is how many field loads compiles have emitted so far.
func FieldLoadsForTest() uint64 { return fieldLoads.Load() }

// FieldStoresForTest is how many field stores compiles have emitted so far.
func FieldStoresForTest() uint64 { return fieldStores.Load() }
