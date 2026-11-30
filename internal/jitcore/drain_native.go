//go:build amd64 || arm64

package jitcore

import "unsafe"

// drainJobs is DrainJobs's loop (drain_<arch>.s).
//
//go:noescape
func drainJobs(arena *byte, st *DrainState) uint64

// DrainJobs runs the microtask job queue (mem.HdrJobHead) in machine code while its jobs are
// .then reactions with no result capability whose source settled: the outcome's handler, a
// JavaScript function of the running realm the call kernel would enter directly with one argument,
// is entered as Go's callNativePlain enters it (a frame past the top one, the sentinel record) and
// returns into the loop; no handler passes a fulfillment through. A primitive result fulfills the
// derived promise, whose reactions join the queue. It stops at an empty queue and at a job it does
// not run, and hands Go the rest of a job it cannot finish (see the Drain* answers). Jobs of other
// kinds drainMore does: a PromiseResolveThenableJob of a plain promise, a react to with nothing to do.
func DrainJobs(arena []byte, st *DrainState) uint64 {
	return drainJobs(unsafe.SliceData(arena), st)
}
