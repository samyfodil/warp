package mem

import (
	"sync/atomic"
	"testing"
	"time"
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

// A request held between its two stores while the owner withdraws it: the withdrawal must not leave
// the word set with no request behind it, or every poll of the word stops for nothing (a builtin's
// kernel asked to poll ran again forever after an Interrupt whose flag a run saw and ClearInterrupt
// cleared before the interrupting goroutine wrote the word).
func TestWithdrawalWaitsOutARequestMidway(t *testing.T) {
	for _, tc := range []struct {
		name     string
		request  func(m *Memory)
		withdraw func(m *Memory)
		set      func(m *Memory) bool
	}{
		{"interrupt", (*Memory).RequestInterrupt, (*Memory).ClearInterrupt, (*Memory).InterruptPending},
		{"attention",
			func(m *Memory) { m.SetAttention(AttnSwitch) },
			func(m *Memory) { m.ClearAttention(AttnSwitch) },
			func(m *Memory) bool {
				return m.AttentionRequested(AttnSwitch) || m.Attention()>>32&uint64(AttnSwitch) != 0
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New(1<<24, 1<<16)
			midway, release := make(chan struct{}), make(chan struct{})
			requestMidway = func() { close(midway); <-release }
			defer func() { requestMidway = nil }()
			requested := make(chan struct{})
			go func() { tc.request(m); close(requested) }()
			<-midway
			withdrawn := make(chan struct{})
			go func() { tc.withdraw(m); close(withdrawn) }()
			select {
			case <-withdrawn:
			case <-time.After(20 * time.Millisecond):
			}
			close(release)
			<-requested
			<-withdrawn
			if tc.set(m) {
				t.Fatalf("word %#x after the withdrawal, request flags %d/%#x", m.Attention(), atomic.LoadUint32(&m.intrReq), atomic.LoadUint32(&m.attnReq))
			}
		})
	}
}
