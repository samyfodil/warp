package parser

// chunkedList accumulates elements into a sequence of geometrically-growing, NEVER-RESIZED chunks,
// flattened into one exactly-sized slice once, at the end (finish). It exists because class bodies
// can have thousands of members (test262 does), and ast.ClassField/ClassMethod are large structs
// that a single doubling-and-copying backing array would move over and over. A chunk, once
// allocated, is filled to its capacity and never touched again; only finish copies each element
// a second time.
type chunkedList[T any] struct {
	chunks [][]T
}

func (c *chunkedList[T]) append(v T) {
	n := len(c.chunks)
	if n == 0 || len(c.chunks[n-1]) == cap(c.chunks[n-1]) {
		size := 8
		if n > 0 {
			size = cap(c.chunks[n-1]) * 2
			if size > 4096 {
				size = 4096
			}
		}
		c.chunks = append(c.chunks, make([]T, 0, size))
		n++
	}
	last := &c.chunks[n-1]
	*last = append(*last, v)
}

// append2 appends two elements as one unit (parseClass's `accessor` desugaring installs a get/set
// method pair in one step).
func (c *chunkedList[T]) append2(a, b T) {
	c.append(a)
	c.append(b)
}

// len reports the total element count across all chunks, O(number of chunks); it is for rare
// member-count checks, not the per-member path.
func (c *chunkedList[T]) len() int {
	n := 0
	for _, chunk := range c.chunks {
		n += len(chunk)
	}
	return n
}

// finish flattens every chunk into one exactly-sized slice, nil for an empty list (callers must
// never see a non-nil empty slice).
func (c *chunkedList[T]) finish() []T {
	n := 0
	for _, chunk := range c.chunks {
		n += len(chunk)
	}
	if n == 0 {
		return nil
	}
	out := make([]T, 0, n)
	for _, chunk := range c.chunks {
		out = append(out, chunk...)
	}
	return out
}
