package v8

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// v8Lib is the package's modules in a Runtime, v8, internal/heap_utils and
// internal/v8/startup_snapshot, with the frames of their files.
type v8Lib struct {
	r                 *js.Runtime
	l                 *goutil.Lib
	fv8, fheap, fsnap *goutil.Frames

	heap *heapUtils
	snap *startupSnapshot
}

type v8LibKey struct{}

func libOf(r *js.Runtime) *v8Lib {
	if lib, ok := r.Data(v8LibKey{}).(*v8Lib); ok {
		return lib
	}
	lib := &v8Lib{
		r: r, l: goutil.NewLib(r), fv8: goutil.NewFrames(r, v8Script), fheap: goutil.NewFrames(r, heapUtilsScript),
		fsnap: goutil.NewFrames(r, startupSnapshotScript),
	}
	r.SetData(v8LibKey{}, lib)
	return lib
}
