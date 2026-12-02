package runtime

import "github.com/samyfodil/warp/internal/mem"

// A hostResource is what an object holds of the host's: a winreg PyHKEY's open handle, a _winapi
// Overlapped's operation. release lets go of it when the object dies, whichever way it dies.
type hostResource interface {
	release(r *Runtime, obj mem.Ref)
}

// holdHost records that obj holds res.
func (r *Runtime) holdHost(obj mem.Ref, res hostResource) {
	if r.hostHeld == nil {
		r.hostHeld = map[mem.Ref]hostResource{}
	}
	r.hostHeld[obj] = res
}

// hostHeldDied lets go of what obj, which is dying, holds of the host's.
func (r *Runtime) hostHeldDied(obj mem.Ref) {
	if res, ok := r.hostHeld[obj]; ok {
		delete(r.hostHeld, obj)
		res.release(r, obj)
	}
}

// hostHeldPass lets go of what the objects a collection finds dead hold of the host's.
func (r *Runtime) hostHeldPass() {
	for obj := range r.hostHeld {
		if !r.m.IsMarked(obj) && !r.m.IsPinned(obj) {
			r.hostHeldDied(obj)
		}
	}
}
