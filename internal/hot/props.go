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

// propFeedback is a Feedback with the property accesses' own and prototype entries of one function
// added (tier2.PropFeedback), from what their inline-cache entries recorded.
type propFeedback struct {
	tier2.Feedback
	fn     *tier2.Fn
	props  map[int][2]int
	protos map[int]protoSite
}

// protoSite is a prototype read's shape word (tier2.OpLoadProto) and the prototype's entry.
type protoSite struct {
	at  uint32
	own int
}

func (p *propFeedback) Prop(fn *tier2.Fn, ip int) (int, int, bool) {
	if fn.Proto != p.fn.Proto {
		return 0, 0, false
	}
	e, ok := p.props[ip]
	return e[0], e[1], ok
}

func (p *propFeedback) Proto(fn *tier2.Fn, ip int) (uint32, int, bool) {
	if fn.Proto != p.fn.Proto {
		return 0, 0, false
	}
	s, ok := p.protos[ip]
	return s.at, s.own, ok
}

// withProps is fb with the own entries the property sites of src's feedback f found their names at,
// for the GETPROP sites that read plain objects only and the SETPROP sites: those of the inline-cache
// entry's field ways (value.ICLoadField, at most two, one for a write) when every way it filled is
// one, else, when it filled none, its index word (value.ICIndexOff: for a read up to the first
// extension cell's, for a write a direct entry past entry 0, as an entry that filled nothing reads as
// entry 0 and an append leaves it so). A site with a way of another kind (a prototype's or a chain's
// hit) has none. A GETPROP site whose one way is a prototype's (value.ICLoadProto) reads that
// prototype's entry, behind its copy's shape word (SiteFeedback.At). fb itself when f has no such
// site.
func withProps(fb tier2.Feedback, src *tier2.Fn, f *baseline.Feedback) tier2.Feedback {
	if f == nil {
		return fb
	}
	props, protos := map[int][2]int{}, map[int]protoSite{}
	for i := range f.Sites {
		s := &f.Sites[i]
		set := s.Op == bytecode.OpSetProp
		if !set && (s.Op != bytecode.OpGetProp || s.Recv != baseline.RecvPlain) {
			continue
		}
		if w, ok := protoWay(s); ok && !set {
			if own := int(s.IC[(value.ICWayHandlerOff+w*value.ICWaySize)/4] & value.ICHandlerIndex); own < value.DirectProps {
				protos[int(s.PC)] = protoSite{s.At + uint32(value.ICWayShapeOff+w*value.ICWaySize), own}
			}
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
		case n == 0 && (set && own > 0 && own < value.DirectProps || !set && own < value.DirectProps+value.ExtProps):
			e[0] = own
		case n == 0:
			continue
		}
		props[int(s.PC)] = e
	}
	if len(props) == 0 && len(protos) == 0 {
		return fb
	}
	return &propFeedback{Feedback: fb, fn: src, props: props, protos: protos}
}

// protoWay is the way of site s's entry when it filled one way only, a prototype's
// (value.ICLoadProto), and the code may read its copy (SiteFeedback.At).
func protoWay(s *baseline.SiteFeedback) (int, bool) {
	way := -1
	for w := range value.ICWays {
		if s.IC[(value.ICWayShapeOff+w*value.ICWaySize)/4] == value.ICWayEmpty {
			continue
		}
		if way >= 0 {
			return 0, false
		}
		way = w
	}
	ok := way >= 0 && s.At != 0 && s.IC[(value.ICWayHandlerOff+way*value.ICWaySize)/4]>>value.ICKindShift == value.ICLoadProto
	return way, ok
}

// fieldEntry is the direct entry a field way's handler h names the value of, up to a bigger cell's
// that a field load reaches (one past value.DirectProps).
func fieldEntry(h uint32) (int, bool) {
	const first = mem.CellHeaderSize + value.ObjEntriesOff + value.PropValueOff
	if h>>value.ICKindShift != value.ICLoadField || h < first || (h-first)%value.PropEntrySize != 0 {
		return 0, false
	}
	e := int(h-first) / value.PropEntrySize
	return e, e < value.DirectProps+value.ExtProps
}

// fieldLoads counts the field loads (tier2.OpLoadField) compiles emitted.
var fieldLoads atomic.Uint64

// fieldStores counts the field stores (tier2.OpStoreField) compiles emitted.
var fieldStores atomic.Uint64

// protoLoads counts the prototype loads (tier2.OpLoadProto) compiles emitted.
var protoLoads atomic.Uint64

// ProtoLoadsForTest is how many prototype loads compiles have emitted so far.
func ProtoLoadsForTest() uint64 { return protoLoads.Load() }

// FieldLoadsForTest is how many field loads compiles have emitted so far.
func FieldLoadsForTest() uint64 { return fieldLoads.Load() }

// FieldStoresForTest is how many field stores compiles have emitted so far.
func FieldStoresForTest() uint64 { return fieldStores.Load() }
