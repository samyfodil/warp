package mem

// externalSoftLimit is how far the memory the cells hold outside the arena may grow past what the
// last full collection left before a full collection is due: V8's kExternalAllocationSoftLimit.
var externalSoftLimit uintptr = 64 << 20

// AddExternal counts n bytes more that the arena's cells hold outside it (V8's external memory: a
// SharedArrayBuffer's store), and SubExternal n fewer. Such a cell is small, and the runtime gives
// the memory back once a full collection finds the cell dead: an arena that does not grow, or whose
// collections are minor ones, held it however much it grew. Once it has grown by externalSoftLimit
// since the last full collection (ExternalCollected), a full collection is due (ExternalDue): the
// heap is under pressure until one runs, and the trigger comes down to the heap in use, so the inline
// allocators' next miss reaches a safe point.
func (m *Memory) AddExternal(n uintptr) {
	m.external += n
	if m.ExternalDue() {
		m.gcNextAt = min(m.gcNextAt, m.liveHeap())
		m.publishLimit(m.bufferEnd())
		m.syncGCAttention()
	}
}

// SubExternal counts n bytes fewer held outside the arena.
func (m *Memory) SubExternal(n uintptr) { m.external -= min(n, m.external) }

// ExternalDue reports whether the memory held outside the arena asks for a full collection.
func (m *Memory) ExternalDue() bool { return m.external > m.externalBase+externalSoftLimit }

// ExternalCollected tells the memory that a full collection gave back the outside memory of the
// cells it found dead: what is left is the base the next one is due from.
func (m *Memory) ExternalCollected() {
	m.externalBase = m.external
	m.syncGCAttention()
}

// External is the memory the cells hold outside the arena, as AddExternal and SubExternal counted it.
func (m *Memory) External() uintptr { return m.external }
