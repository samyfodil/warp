package runtime

import "github.com/samyfodil/warp/internal/value"

// The argument stack: the Go-side argument vectors a call boundary builds (PerformCall / PerformConstruct, a sort
// comparator, a collection adder) come from one reused buffer instead of a heap slice per call.
//
// Contract: an args slice is valid until the call returns; copy what must outlive it (newBoundFunction copies its
// bound args into an arena array). zzArgPoison overwrites released slots in tests so a violation reads as a wrong value.
//
// Slots are taken and released in LIFO order (argMark / argRelease). A slice is capped at its length, so an append
// by the callee reallocates, and a buffer that has to grow is replaced, not resized.
//
// The taken slots are roots (markRootSet): a callee can run script that collects before its frame takes them (a
// proxy's trap lookup). So a taker fills its slots before anything that can collect, and a replacing buffer starts
// with a copy of the taken ones, which their owners, holding slices of the old buffer, no longer write.
type argStack struct {
	buf []value.Value
	sp  int
}

// zzArgPoison (tests only) poisons released argument slots.
var zzArgPoison bool

// argTake returns n slots and the mark that releases them. A buffer too small is replaced at the same sp; the old
// slots stay unused until their owners release, so a release is always just sp = mark.
func (vm *VM) argTake(n int) ([]value.Value, int) {
	s := &vm.args
	mark := s.sp
	if s.sp+n > len(s.buf) {
		size := max(64, 2*len(s.buf))
		for size < s.sp+n {
			size *= 2
		}
		buf := make([]value.Value, size)
		copy(buf, s.buf[:s.sp])
		s.buf = buf
	}
	v := s.buf[s.sp : s.sp+n : s.sp+n]
	s.sp += n
	return v, mark
}

// argRelease returns the slots taken by the argTake that produced mark.
func (vm *VM) argRelease(mark int) {
	s := &vm.args
	if zzArgPoison {
		for i := mark; i < s.sp; i++ {
			s.buf[i] = argPoison
		}
	}
	s.sp = mark
}

// argPoison is what a released slot reads as under zzArgPoison: a Number no test computes.
var argPoison = value.Number(-7.7777e300)

// call1 / call2 are vm.Call with a one- or two-value argument vector from the argument stack.
func (vm *VM) call1(fn, this, a value.Value) (value.Value, error) {
	argv, mark := vm.argTake(1)
	argv[0] = a
	r, err := vm.Call(fn, this, argv)
	vm.argRelease(mark)
	return r, err
}

func (vm *VM) call2(fn, this, a, b value.Value) (value.Value, error) {
	argv, mark := vm.argTake(2)
	argv[0], argv[1] = a, b
	r, err := vm.Call(fn, this, argv)
	vm.argRelease(mark)
	return r, err
}

// SetArgPoisonForTest turns on poisoning of released argument slots.
func SetArgPoisonForTest(v bool) (restore func()) {
	old := zzArgPoison
	zzArgPoison = v
	return func() { zzArgPoison = old }
}

func (vm *VM) call3(fn, this, a, b, c value.Value) (value.Value, error) {
	argv, mark := vm.argTake(3)
	argv[0], argv[1], argv[2] = a, b, c
	r, err := vm.Call(fn, this, argv)
	vm.argRelease(mark)
	return r, err
}

func (vm *VM) call4(fn, this, a, b, c, d value.Value) (value.Value, error) {
	argv, mark := vm.argTake(4)
	argv[0], argv[1], argv[2], argv[3] = a, b, c, d
	r, err := vm.Call(fn, this, argv)
	vm.argRelease(mark)
	return r, err
}

// exitScratch is the native driver's room for a call exit's operand region, carried values and
// argument vector, taken from the top as argStack is. They are dead once the exit's call is
// dispatched, because the registry entry and the callee hold copies, so a driver resets the scratch to
// its own mark at each turn of its loop, driveNative to its caller's on the way out, and a call exit
// allocates nothing.
type exitScratch struct {
	words    []uint64
	pairs    [][2]uint64
	wsp, psp int
}

func (s *exitScratch) takeWords(n int) []uint64 {
	if s.wsp+n > len(s.words) {
		s.words = make([]uint64, max(64, 2*len(s.words), 2*(s.wsp+n)))
	}
	v := s.words[s.wsp : s.wsp+n : s.wsp+n]
	s.wsp += n
	return v
}

func (s *exitScratch) takePairs(n int) [][2]uint64 {
	if s.psp+n > len(s.pairs) {
		s.pairs = make([][2]uint64, max(32, 2*len(s.pairs), 2*(s.psp+n)))
	}
	v := s.pairs[s.psp : s.psp+n : s.psp+n]
	s.psp += n
	return v
}
