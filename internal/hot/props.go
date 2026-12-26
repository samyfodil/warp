//go:build arm64 || amd64

package hot

import (
	"sync/atomic"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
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

// withProps is fb with the own entries the property sites of src's feedback f found their names at,
// for the GETPROP sites that read plain objects only and the SETPROP sites: those of the inline-cache
// entry's field ways (value.ICLoadField, at most two, one for a write) when every way it filled is
// one, else, when it filled none, its index word (value.ICIndexOff; for a write only past entry 0,
// as an entry that filled nothing reads as entry 0 and an append leaves it so). A site with a way of
// another kind (a prototype's or a chain's hit) has none. fb itself when f has no such site.
func withProps(fb tier2.Feedback, src *tier2.Fn, f *baseline.Feedback) tier2.Feedback {
	if f == nil {
		return fb
	}
	props := map[int][2]int{}
	for i := range f.Sites {
		s := &f.Sites[i]
		set := s.Op == bytecode.OpSetProp
		if !set && (s.Op != bytecode.OpGetProp || s.Recv != baseline.RecvPlain) {
			continue
		}
		e, n, ok := [2]int{-1, -1}, 0, true
		for w := range value.ICWays {
			shape, h := s.IC[(value.ICWayShapeOff+w*value.ICWaySize)/4], s.IC[(value.ICWayHandlerOff+w*value.ICWaySize)/4]
			if shape == value.ICWayEmpty {
				continue
			}
			own, field := fieldEntry(h)
			switch {
			case !field:
				ok = false
			case own == e[0] || own == e[1]:
			case n == 2:
				ok = false
			default:
				e[n] = own
				n++
			}
		}
		switch own := int(s.IC[value.ICIndexOff/4]); {
		case !ok || set && n > 1:
			continue
		case n == 0 && own < value.DirectProps && (!set || own > 0):
			e[0] = own
		case n == 0:
			continue
		}
		props[int(s.PC)] = e
	}
	if len(props) == 0 {
		return fb
	}
	return &propFeedback{Feedback: fb, fn: src, props: props}
}

// fieldEntry is the direct entry a field way's handler h names the value of.
func fieldEntry(h uint32) (int, bool) {
	const first = mem.CellHeaderSize + value.ObjEntriesOff + value.PropValueOff
	if h>>value.ICKindShift != value.ICLoadField || h < first || (h-first)%value.PropEntrySize != 0 {
		return 0, false
	}
	e := int(h-first) / value.PropEntrySize
	return e, e < value.DirectProps
}

// fieldLoads counts the field loads (tier2.OpLoadField) compiles emitted.
var fieldLoads atomic.Uint64

// fieldStores counts the field stores (tier2.OpStoreField) compiles emitted.
var fieldStores atomic.Uint64

// FieldLoadsForTest is how many field loads compiles have emitted so far.
func FieldLoadsForTest() uint64 { return fieldLoads.Load() }

// FieldStoresForTest is how many field stores compiles have emitted so far.
func FieldStoresForTest() uint64 { return fieldStores.Load() }
