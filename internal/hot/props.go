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
// the inline-cache entry's own index (value.ICIndexOff), the second always -1, for the GETPROP sites
// that read plain objects only and the SETPROP sites whose index is past entry 0 (an entry that filled
// nothing reads as entry 0, as an append leaves it). A site whose entry filled no own index (a
// prototype's or a chain's hit, a shaped receiver's: a way) has none. fb itself when f has no such
// site.
func withProps(fb tier2.Feedback, src *tier2.Fn, f *baseline.Feedback) tier2.Feedback {
	if f == nil {
		return fb
	}
	props := map[int][2]int{}
	for i := range f.Sites {
		s := &f.Sites[i]
		own := int(s.IC[value.ICIndexOff/4])
		filled := false
		for w := range value.ICWays {
			filled = filled || s.IC[(value.ICWayShapeOff+w*value.ICWaySize)/4] != value.ICWayEmpty
		}
		switch {
		case s.Op == bytecode.OpSetProp:
			if own > 0 && own < value.DirectProps && !filled {
				props[int(s.PC)] = [2]int{own, -1}
			}
			continue
		case s.Op != bytecode.OpGetProp || s.Recv != baseline.RecvPlain:
			continue
		}
		if filled && own == 0 || own >= value.DirectProps {
			continue
		}
		props[int(s.PC)] = [2]int{own, -1}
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
