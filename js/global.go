package js

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// Global is a reference to a JS object that Go keeps across calls, V8's v8::Global: strong, so the
// object stays alive while Go holds it, until SetWeak lets the collector take the object once
// nothing in JS refers to it. A binding object keeps its JS wrapper this way, strong while it is
// active and weak after (node's BaseObject MakeWeak), which a plain Value cannot do: a Value is a
// root for as long as Go holds it, and a wrapper whose Go data holds a Value of the wrapper is a
// cycle the collector can never break.
//
// Its methods run on the Runtime's goroutine. A Global Go drops without Reset is released after the
// Go collector finds it.
type Global struct {
	ref *globalRef
}

type globalRef struct {
	r *Runtime
	s *globalSlot
}

// globalSlot is a Global's place in the root tables, apart from the Global so the cleanup that
// releases it does not keep the Global alive.
type globalSlot struct {
	slot       int
	weak, live bool
}

// globalReleases are the slots of Globals the Go collector found, released on the Runtime's goroutine.
type globalReleases struct {
	mu     sync.Mutex
	slots  []*globalSlot
	queued atomic.Bool // slots is not empty, read without the lock
}

type globalCleanup struct {
	q *globalReleases
	s *globalSlot
}

// NewGlobal keeps v, an object, strongly.
func (r *Runtime) NewGlobal(v Value) (Global, error) {
	if r.faultErr != nil {
		return Global{}, r.faultErr
	}
	raw, err := r.raw(v)
	if err != nil {
		return Global{}, err
	}
	if !raw.IsObjectLike() {
		return Global{}, r.ThrowTypeError("NewGlobal: not an object")
	}
	s := &globalSlot{slot: r.takeSlot(), live: true}
	r.vm.SetHostRoot(s.slot, raw)
	g := &globalRef{r: r, s: s}
	runtime.AddCleanup(g, func(c globalCleanup) {
		c.q.mu.Lock()
		c.q.slots = append(c.q.slots, c.s)
		c.q.queued.Store(true)
		c.q.mu.Unlock()
	}, globalCleanup{r.globalReleased, s})
	return Global{g}, nil
}

// Value is the object, false once Reset or, when weak, collected.
func (g Global) Value() (Value, bool) {
	if g.ref == nil || !g.ref.s.live || g.ref.r.faultErr != nil {
		return Value{}, false
	}
	r, s := g.ref.r, g.ref.s
	raw := r.vm.HostRoot(s.slot)
	if s.weak {
		raw = r.vm.WeakHostRoot(s.slot)
	}
	if !raw.IsObjectLike() {
		return Value{}, false
	}
	v, err := r.wrap(raw)
	return v, err == nil
}

// SetWeak lets the collector take the object once nothing else keeps it.
func (g Global) SetWeak() {
	if g.ref == nil || !g.ref.s.live || g.ref.s.weak {
		return
	}
	r, s := g.ref.r, g.ref.s
	raw := r.vm.HostRoot(s.slot)
	r.releaseSlot(s)
	s.slot, s.weak, s.live = r.takeWeakSlot(), true, true
	r.vm.SetWeakHostRoot(s.slot, raw)
}

// ClearWeak makes the reference strong again, while the object is alive.
func (g Global) ClearWeak() {
	if g.ref == nil || !g.ref.s.live || !g.ref.s.weak {
		return
	}
	r, s := g.ref.r, g.ref.s
	raw := r.vm.WeakHostRoot(s.slot)
	r.releaseSlot(s)
	if !raw.IsObjectLike() {
		return
	}
	s.slot, s.weak, s.live = r.takeSlot(), false, true
	r.vm.SetHostRoot(s.slot, raw)
}

// Reset drops the reference.
func (g Global) Reset() {
	if g.ref != nil {
		g.ref.r.releaseSlot(g.ref.s)
	}
}

// releaseSlot hands s's slot back.
func (r *Runtime) releaseSlot(s *globalSlot) {
	if !s.live {
		return
	}
	s.live = false
	if s.weak {
		r.vm.ClearWeakHostRoot(s.slot)
		r.freeWeak = append(r.freeWeak, s.slot)
		return
	}
	r.vm.ClearHostRoot(s.slot)
	r.freeSlots = append(r.freeSlots, s.slot)
}

// releaseDroppedGlobals releases the slots of the Globals Go dropped without Reset.
func (r *Runtime) releaseDroppedGlobals() {
	q := r.globalReleased
	if !q.queued.Load() {
		return
	}
	q.mu.Lock()
	slots := q.slots
	q.slots = nil
	q.queued.Store(false)
	q.mu.Unlock()
	for _, s := range slots {
		r.releaseSlot(s)
	}
}

// takeSlot is a free strong root slot.
func (r *Runtime) takeSlot() int {
	if n := len(r.freeSlots); n > 0 {
		s := r.freeSlots[n-1]
		r.freeSlots = r.freeSlots[:n-1]
		return s
	}
	r.nextSlot++
	return r.nextSlot - 1
}

func (r *Runtime) takeWeakSlot() int {
	if n := len(r.freeWeak); n > 0 {
		s := r.freeWeak[n-1]
		r.freeWeak = r.freeWeak[:n-1]
		return s
	}
	r.nextWeak++
	return r.nextWeak - 1
}
