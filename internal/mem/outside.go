package mem

import "runtime"

// Outside returns n zeroed bytes that are not Go heap, given back to the system once owner is
// unreachable, for data that lives as long as owner and is too large to be worth the Go collector's
// pacing, which keeps a heap at a multiple of what it holds; nil where the system cannot reserve
// them. Nothing may keep a slice of them past owner.
func Outside[T any](owner *T, n int) []byte {
	if n <= 0 {
		return nil
	}
	r := reserve(uintptr(n))
	if r == nil {
		return nil
	}
	if !commit(r, uintptr(n)) {
		unreserve(r)
		return nil
	}
	runtime.AddCleanup(owner, unreserve, r)
	return r[:n:n]
}
