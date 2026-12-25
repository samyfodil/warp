package mem

import (
	"runtime"
	"sync/atomic"
	"unsafe"
)

// The attention word is the high u32 of the 8-byte word at HdrInterrupt; the low u32 is the interrupt
// flag generated code polls. One load of the word answers whether anything wants the owner's
// attention: an interrupt, a finished background compile, heap pressure, a young generation over its
// threshold, a thread switch, a callback the embedder queued. A request is recorded in attnReq before
// the word is written, so a grow that moves the backing republishes it (publishInterruptWord).
const (
	AttnJITReady uint32 = 1 << iota // a compile worker published code
	AttnGC                          // HeapPressure(), for a memory whose cells all come from Go's alloc (a cell prefix)
	AttnYoung                       // a runtime's young generation reached the birth mark
	AttnSwitch                      // another thread or a signal asks for the runtime's lock
	AttnHost                        // the embedder queued a callback for the owner's next safe point
)

// AttnWord is the Attention() value for the attention bits b.
func AttnWord(b uint32) uint64 { return uint64(b) << 32 }

// Attention loads the word at HdrInterrupt: the interrupt flag in the low half, AttnWord(bits) in the
// high half.
func (m *Memory) Attention() uint64 {
	w := atomic.LoadUint64((*uint64)(atomic.LoadPointer(&m.intrPtr)))
	runtime.KeepAlive(m) // the word lies in a backing m's cleanup gives back
	return w
}

// SetAttention raises bits. Safe from any goroutine, with RequestInterrupt's protocol: the request is
// recorded first, and a grow republishes the word from it.
func (m *Memory) SetAttention(bits uint32) {
	atomic.AddInt32(&m.requesting, 1)
	atomic.OrUint32(&m.attnReq, bits)
	if requestMidway != nil {
		requestMidway()
	}
	atomic.OrUint32(attnWord(atomic.LoadPointer(&m.intrPtr)), bits)
	atomic.AddInt32(&m.requesting, -1)
}

// ClearAttention withdraws bits (the owner, before it services what they ask for, so a request that
// arrives meanwhile sets them again).
func (m *Memory) ClearAttention(bits uint32) {
	atomic.AndUint32(&m.attnReq, ^bits)
	m.settle()
	w := attnWord(atomic.LoadPointer(&m.intrPtr))
	atomic.AndUint32(w, ^bits)
	if r := atomic.LoadUint32(&m.attnReq) & bits; r != 0 {
		atomic.OrUint32(w, r)
	}
}

// AttentionRequested reports whether any of bits is raised.
func (m *Memory) AttentionRequested(bits uint32) bool { return atomic.LoadUint32(&m.attnReq)&bits != 0 }

// SetBirthMark raises AttnYoung once the births list holds n cells; n < 0 means never. The mark is
// checked as cells are born, and a list already at it raises the bit now.
func (m *Memory) SetBirthMark(n int) {
	m.birthMark = n
	m.flushBirthLog()
	if n >= 0 && len(m.births) >= n {
		m.SetAttention(AttnYoung)
	}
}

func attnWord(intr unsafe.Pointer) *uint32 {
	return (*uint32)(unsafe.Add(intr, HdrAttention-HdrInterrupt))
}

// syncGCAttention raises or clears AttnGC to equal HeapPressure(). The owner only. A memory without a
// cell prefix allocates inline as well, where no Go code sees the trigger crossed, so it keeps no
// AttnGC and its births pay nothing for it.
func (m *Memory) syncGCAttention() {
	if m.prefix == 0 {
		return
	}
	if m.HeapPressure() {
		m.SetAttention(AttnGC)
	} else {
		m.ClearAttention(AttnGC)
	}
}
