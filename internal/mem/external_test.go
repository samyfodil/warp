package mem

import "testing"

// The memory the cells hold outside the arena asks for a full collection once it has grown by
// externalSoftLimit since the last one, and the trigger comes down for the inline allocators: the
// heap is under pressure until the runtime tells the memory a full collection gave back what it
// could, and from there the next one is due after the same growth.
func TestExternalDue(t *testing.T) {
	m := New(1<<22, 1<<12)
	mustAlloc(t, m, 1, 64)
	if m.HeapPressure() {
		t.Fatal("pressure on a fresh heap")
	}
	m.AddExternal(externalSoftLimit)
	if m.ExternalDue() || m.HeapPressure() {
		t.Fatal("due at the soft limit itself")
	}
	m.AddExternal(1)
	if !m.ExternalDue() || !m.HeapPressure() {
		t.Fatal("not due past the soft limit")
	}
	if m.gcNextAt > m.liveHeap() {
		t.Fatalf("trigger %d above the heap in use %d", m.gcNextAt, m.liveHeap())
	}
	m.SubExternal(externalSoftLimit - 8)
	m.ExternalCollected()
	if m.ExternalDue() || m.External() != 9 {
		t.Fatalf("due %v after a full collection, %d held", m.ExternalDue(), m.External())
	}
	m.AddExternal(externalSoftLimit)
	if m.ExternalDue() {
		t.Fatal("due at the soft limit past the new base")
	}
	m.AddExternal(1)
	if !m.ExternalDue() {
		t.Fatal("not due past the soft limit from the new base")
	}
}
