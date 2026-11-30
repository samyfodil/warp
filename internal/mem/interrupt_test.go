package mem

import (
	"sync/atomic"
	"testing"
	"unsafe"
)

// RequestInterrupt stores the preemption value into the word HdrGPreempt points at, the running
// goroutine's g.stackguard0, so a native back edge that tests only that word sees the interrupt; it
// leaves the word alone while no goroutine is recorded.
func TestRequestInterruptPreemptsRunner(t *testing.T) {
	old := preemptValue
	defer func() { preemptValue = old }()
	SetPreemptValue(0xabc)

	m := New(1<<24, 1<<16)
	m.RequestInterrupt() // nothing recorded yet: must not fault
	m.ClearInterrupt()
	var guard uintptr
	atomic.StorePointer((*unsafe.Pointer)(unsafe.Pointer(&m.Bytes()[HdrGPreempt])), unsafe.Pointer(&guard))
	m.RequestInterrupt()
	if guard != 0xabc {
		t.Fatalf("stackguard word = %#x after RequestInterrupt, want 0xabc", guard)
	}
	guard = 0
	m.publishInterruptWord()
	if guard != 0xabc {
		t.Fatalf("stackguard word = %#x after republishing a pending request, want 0xabc", guard)
	}
}
