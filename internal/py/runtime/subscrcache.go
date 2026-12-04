package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The subscript kinds fillSubscr caches, by the special method each runs.
const (
	subscrGet = iota
	subscrSet
	subscrContains
	subscrKinds
)

var subscrNames = [subscrKinds]string{"__getitem__", "__setitem__", "__contains__"}

// fillSubscr records at entry e of a subscript, a store to one or a membership test (kind k) that
// inst, an instance of a dict subclass, runs the special method with dict's own: its class at its
// version tag, whose MRO's dicts the tag covers, lets the templates take the instance's base dict.
func (r *Runtime) fillSubscr(s *icSites, e int, inst Value, k int) {
	if e < 0 || !r.icTakesFills(s, e) || r.instBase(mem.Ref(inst.Payload)).Kind != model.KDict {
		return
	}
	cls := r.instClass(mem.Ref(inst.Payload))
	if cls.Kind != model.KClass {
		return
	}
	v := r.assignVersion(cls)
	if v == 0 || r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask == value.PyICSubscrBase &&
		r.icWord(s, e, value.PyICOwnerOff) == uint32(cls.Payload) && r.icWord(s, e, value.PyICVersionOff) == v {
		return
	}
	own := r.dictOwn[k]
	if own.Kind == 0 {
		var ok bool
		if own, ok = r.lookup(typeValue(tyDict), subscrNames[k]); !ok {
			return
		}
		r.dictOwn[k] = own
	}
	if cv, found := r.lookup(cls, subscrNames[k]); found && cv == own {
		r.icSet(s, e, value.PyICSubscrBase, v, uint32(cls.Payload), 0, 0, 0, Value{})
	}
}
