package runtime

// Off-arena SharedArrayBuffer backing stores.
//
// A mem.Ref is arena-relative and a Memory is not safe for concurrent use, so a second agent (a second
// VM on a second goroutine) cannot hold a reference into another VM's arena: its next sweep would free
// bytes the other agent is still reading. A SharedArrayBuffer's bytes therefore live here, in a
// process-global registry, and the TagArrayBuffer cell carries only a u32 handle. A handle is not a
// Ref, so the cell stays a GC leaf.
//
// Lifetime is a per-VM refcount with one ref per handle per VM, never per cell, so death accounting is a
// set difference: a VM adopts a handle when it creates or receives the buffer, collect() censuses every
// live shared cell while marking, and right after Sweep releases `adopted minus census`.
//
// The registry map is the Go-GC root for the bytes and nothing here frees memory, so a refcount bug
// degrades to a leak or a stale read, never to corruption. If a manual free appears in this file, the
// design has been left behind.
//
// Handles come from a monotonic counter and are never recycled, so a stale handle can only fail to
// resolve, never resolve to a different store.

import (
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"

	"github.com/samyfodil/warp/internal/value"
)

// sabStore is one SharedArrayBuffer's backing store. Allocated once at its final capacity
// (growable ? maxByteLength : byteLength) so the bytes never move: a second agent's view of them has to
// stay valid without any cross-VM handshake.
type sabStore struct {
	// words, not a []byte: Go's tiny allocator can return a sub-8-aligned block for a small odd size, and
	// BigInt64Array atomics need 8-byte alignment.
	words []uint64
	// ext, when set, is the store's bytes in place of words: an embedder's, at their final capacity and
	// 8-aligned (a shared WebAssembly memory's). extLen is how many of them are in use now, the
	// byteLength a buffer made over the store gets; each buffer keeps its own (value.ABExternal).
	ext    []byte
	extLen func() uint32
	// byteLen is shared mutable state: grow publishes the new length here and every agent's byteLength
	// getter, view length and bounds check reads it back. Monotonic, so a plain atomic word suffices.
	byteLen    atomic.Uint32
	maxByteLen uint32
	growable   bool
	handle     uint32 // this store's registry handle, so a holder of the store can name it (waiter.go)
	refs       int32  // VMs holding this handle; guarded by sabReg.mu
}

// bytes returns the store's whole capacity window. Never nil-checked by callers: a zero-length store
// yields a nil slice, and nil[0:0] is legal.
func (s *sabStore) bytes() []byte {
	if s.ext != nil {
		return s.ext
	}
	if len(s.words) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&s.words[0])), len(s.words)*8)
}

// u32Ptr / u64Ptr address the store as a naturally aligned atomic word, the only way another agent's
// goroutine may touch these bytes (see atomics.go). off must be a multiple of the word size; capacity is
// rounded up to a whole uint64, so the word containing any in-bounds byte is wholly in bounds.
func (s *sabStore) u32Ptr(off uint32) *uint32 {
	return (*uint32)(unsafe.Pointer(&s.bytes()[off]))
}

func (s *sabStore) u64Ptr(off uint32) *uint64 {
	return (*uint64)(unsafe.Pointer(&s.bytes()[off]))
}

// sabReg is the process-global store registry. next starts at 1 so handle 0 is never valid — a
// zeroed cell word cannot be mistaken for a store.
var sabReg = struct {
	mu     sync.Mutex
	next   uint32
	stores map[uint32]*sabStore
}{next: 1, stores: map[uint32]*sabStore{}}

// sabAlloc creates a store and returns its handle with ONE reference already taken, for the VM that
// is creating the buffer. Capacity is fixed here and never changes; grow() only moves byteLen.
func sabAlloc(byteLen, maxByteLen uint32, growable bool) (uint32, *sabStore) {
	capacity := byteLen
	if growable {
		capacity = maxByteLen
	}
	s := &sabStore{words: make([]uint64, (int(capacity)+7)/8), maxByteLen: maxByteLen, growable: growable}
	s.byteLen.Store(byteLen)
	return sabRegister(s), s
}

// sabAllocExternal is sabAlloc for a store over an embedder's bytes, of which length() are in use.
func sabAllocExternal(data []byte, length func() uint32) (uint32, *sabStore) {
	s := &sabStore{ext: data, extLen: length, maxByteLen: uint32(len(data))}
	return sabRegister(s), s
}

// sabRegister gives s a handle, with ONE reference already taken.
func sabRegister(s *sabStore) uint32 {
	s.refs = 1
	sabReg.mu.Lock()
	defer sabReg.mu.Unlock()
	// The counter is u32 because the handle rides a u32 cell field. After a wrap, skipping 0 and anything
	// still resolvable degrades to reusing a long-dead handle, not to overwriting a live store.
	for sabReg.next == 0 || sabReg.stores[sabReg.next] != nil {
		sabReg.next++
	}
	h := sabReg.next
	sabReg.next++
	s.handle = h
	sabReg.stores[h] = s
	return h
}

// HoldSharedStore takes a reference to the store h for a holder outside every VM (an embedder's
// message between agents, as V8's shared_ptr<BackingStore> is held), so h resolves until
// ReleaseSharedStore; false when it no longer resolves.
func HoldSharedStore(h uint32) bool { return sabAddRef(h) != nil }

// ReleaseSharedStore drops a reference HoldSharedStore took.
func ReleaseSharedStore(h uint32) { sabRelease(h) }

// sabAddRef takes one more reference to an existing handle, returning its store (nil if the handle no
// longer resolves — which can only mean it was released while someone still held it).
func sabAddRef(h uint32) *sabStore {
	sabReg.mu.Lock()
	defer sabReg.mu.Unlock()
	s := sabReg.stores[h]
	if s == nil {
		return nil
	}
	s.refs++
	return s
}

// sabRelease drops one reference. At zero the map entry goes and the bytes become ordinary Go garbage.
func sabRelease(h uint32) {
	sabReg.mu.Lock()
	defer sabReg.mu.Unlock()
	s := sabReg.stores[h]
	if s == nil {
		return
	}
	if s.refs--; s.refs <= 0 {
		delete(sabReg.stores, h)
	}
}

// sabLookup resolves a handle WITHOUT taking a reference. Only for assertions and diagnostics: a
// caller that means to keep the store must hold a ref.
func sabLookup(h uint32) *sabStore {
	sabReg.mu.Lock()
	defer sabReg.mu.Unlock()
	return sabReg.stores[h]
}

// sabRefs reports a handle's current reference count (0 if it no longer resolves).
func sabRefs(h uint32) int32 {
	sabReg.mu.Lock()
	defer sabReg.mu.Unlock()
	if s := sabReg.stores[h]; s != nil {
		return s.refs
	}
	return 0
}

// ── per-VM adoption ───────────────────────────────────────────────────────────────

// sabAdoptCreated records the reference sabAlloc already took for this VM.
func (vm *VM) sabAdoptCreated(h uint32, s *sabStore) {
	if vm.sabAdopted == nil {
		vm.sabAdopted = map[uint32]*sabStore{}
	}
	vm.sabAdopted[h] = s
	vm.mem.AddExternal(uintptr(len(s.bytes())))
}

// sabAdopt takes this VM's reference to a handle it did not create (a store handed over from another
// agent). Idempotent: a VM holds exactly one ref per handle no matter how many cells name it. Returns
// nil if the handle no longer resolves.
func (vm *VM) sabAdopt(h uint32) *sabStore {
	if s := vm.sabAdopted[h]; s != nil {
		return s
	}
	s := sabAddRef(h)
	if s == nil {
		return nil
	}
	vm.sabAdoptCreated(h, s)
	return s
}

// sabStoreOf resolves a shared buffer cell's backing store out of this VM's adopted set. A miss means
// the census/reconcile pairing in collect() is broken (see TestSABCensusInvariant); reading on would be a
// stale read of somebody else's buffer, so it panics.
func (vm *VM) sabStoreOf(abCell uint32) *sabStore {
	h := vm.readU32(abCell, value.ABHandleOff)
	if s := vm.sabAdopted[h]; s != nil {
		return s
	}
	panic("vm: SharedArrayBuffer cell names off-arena store handle that this VM has not adopted " +
		"(the mark census and the post-sweep release have come apart)")
}

// sabCensusAdd records that a live shared buffer cell was seen during this mark cycle. Called from
// markInternalCell's TagArrayBuffer arm, the one dispatch every tracer path funnels internal cells
// through.
func (vm *VM) sabCensusAdd(abCell uint32) {
	if len(vm.sabAdopted) == 0 || vm.readU32(abCell, value.ABFlagsOff)&value.ABShared == 0 {
		return
	}
	if vm.sabCensus == nil {
		vm.sabCensus = map[uint32]struct{}{}
	}
	vm.sabCensus[vm.readU32(abCell, value.ABHandleOff)] = struct{}{}
}

// sabCensusBegin clears the per-cycle census. Must run before marking, so the census reflects this
// cycle's live set and nothing older.
func (vm *VM) sabCensusBegin() {
	clear(vm.sabCensus)
}

// sabReconcile releases `adopted minus census`, every store whose last cell just died. Run after Sweep;
// collect()'s early-bail paths need no equivalent: no mark means no sweep means nothing died.
func (vm *VM) sabReconcile() {
	for h, s := range vm.sabAdopted {
		if _, live := vm.sabCensus[h]; !live {
			delete(vm.sabAdopted, h)
			vm.mem.SubExternal(uintptr(len(s.bytes())))
			sabRelease(h)
		}
	}
}

// Close releases this VM's hold on every off-arena SharedArrayBuffer store it adopted, and on the native
// code it installed, and gives its arena's memory back (mem.Memory.Release). A store outlives the VM
// as long as another VM holds it. There is no finalizer backstop: a VM dropped without Close leaks its
// stores (never a stale read). Idempotent.
func (vm *VM) Close() {
	vm.saveProfiles()           // before the arena and its counters go
	vm.StopCPUProfile()         // its ticker preempts the memory's runner until stopped
	vm.closeInterrupts()        // so does a waiting RequestInterrupt's
	vm.SetDeadline(time.Time{}) // an armed timer's callback holds vm until it fires
	vm.releaseWaiters()         // an outstanding Atomics.waitAsync names a promise cell in the arena being dropped
	for h := range vm.sabAdopted {
		sabRelease(h)
	}
	vm.sabAdopted = nil
	vm.sabCensus = nil
	// Free the native code, after retiring the fn table that publishes its addresses.
	if vm.nat.Fns != nil {
		vm.mem.WriteUint64(mem.HdrFnTable, 0)
		vm.nat.Release()
	}
	vm.mem.Release()
}
