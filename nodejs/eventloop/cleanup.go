package eventloop

import (
	"maps"
	"slices"

	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// AddCleanupHook is node's Environment::AddCleanupHook: fn runs when Close frees the loop, the
// hooks newest first. remove takes fn back, as RemoveCleanupHook does. Both run on the loop.
func (loop *EventLoop) AddCleanupHook(fn func()) (remove func()) {
	if loop.cleanupHooks == nil {
		loop.cleanupHooks = map[uint64]func(){}
	}
	loop.cleanupSeq++
	id := loop.cleanupSeq
	loop.cleanupHooks[id] = fn
	return func() { delete(loop.cleanupHooks, id) }
}

// Close is node's FreeEnvironment: the cleanup hooks run, newest first and until none is left,
// the handles and descriptors the program left open are closed, as its process's exit closes
// them, and the runtime is closed. The loop must not be running; it cannot be used afterwards.
func (loop *EventLoop) Close() {
	if loop.freed {
		return
	}
	loop.freed = true
	for len(loop.cleanupHooks) > 0 {
		for _, id := range slices.Backward(slices.Sorted(maps.Keys(loop.cleanupHooks))) {
			if fn, ok := loop.cleanupHooks[id]; ok {
				delete(loop.cleanupHooks, id)
				fn()
			}
		}
	}
	loop.handleWraps.each(func(res *resource) error {
		if h, ok := res.uv.(interface{ Release() }); ok {
			h.Release()
		}
		return nil
	})
	nodehost.Of(loop.vm).CloseAll()
	loop.vm.Close()
}
