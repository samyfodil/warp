package eventloop

import (
	"testing"

	"github.com/samyfodil/warp/js"
)

// An AsyncWrap keeps the async context frame of its creation in a private slot of its object, not in
// a pin: a wrap per distinct frame holds one host root (its object's Global), not two.
//
// Ablate: make NewAsyncWrap set w.frame = loop.currentFrame() for an object too; each wrap then also
// pins its frame.
func TestAsyncWrapFrameTakesNoPin(t *testing.T) {
	loop := newLoop(t)
	const n = 200
	loop.Run(func(vm *js.Runtime) {
		before := vm.HostRoots()
		var wraps []*AsyncWrap
		var frames []js.Value
		for i := 0; i < n; i++ {
			err := vm.HandleScope(func() error {
				frame, err := vm.NewObject()
				if err != nil {
					return err
				}
				obj, err := vm.NewObject()
				if err != nil {
					return err
				}
				vm.SetContinuationData(frame)
				w, err := loop.NewAsyncWrap(obj, 1)
				wraps = append(wraps, w)
				frames = append(frames, frame.Keep())
				return err
			})
			if err != nil {
				t.Error(err)
				return
			}
		}
		// n for the wraps' objects, n for the frames this test keeps to compare.
		if got := vm.HostRoots() - before; got > 2*n+n/10 {
			t.Errorf("%d wraps in distinct frames hold %d host roots, want about %d", n, got, 2*n)
		}
		for i, w := range wraps {
			err := vm.HandleScope(func() error {
				w.enterFrame(vm)
				f, err := vm.ContinuationData()
				if err != nil || !f.SameAs(frames[i]) {
					t.Errorf("wrap %d: frame %v, %v, want the frame it was made in", i, f, err)
				}
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}
	})
}
