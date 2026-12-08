package mem

import (
	"math/rand"
	"slices"
	"testing"
)

// TestLargeClassOrder: largeClass is monotonic in the size, and every class's blocks are smaller
// than the next class's, so the classed fit is in the flat list's best fit's class.
func TestLargeClassOrder(t *testing.T) {
	prev := largeClass(smallGranules<<3 + 8)
	if prev != 0 {
		t.Fatalf("the smallest large block is class %d", prev)
	}
	for sz := uint32(smallGranules<<3 + 16); sz < 1<<22; sz += 8 {
		c := largeClass(sz)
		if c < prev || c > prev+1 {
			t.Fatalf("largeClass(%d) = %d after %d", sz, c, prev)
		}
		prev = c
	}
	if c := largeClass(^uint32(7)); c != largeClasses-1 {
		t.Fatalf("the largest block is class %d, want %d", c, largeClasses-1)
	}
}

// TestLargeBestFitMatchesLinear drives the classed tail against a flat list best-fit model:
// pushes, exact pops and best-fit takes of random sizes. A take must take a fitting block of the
// model's best fit's class, and the best fit itself when that is the requested size's own class.
func TestLargeBestFitMatchesLinear(t *testing.T) {
	m := New(1<<20, 1<<12)
	var model []largeBlock
	rng := rand.New(rand.NewSource(1))
	size := func() uint32 { return uint32(smallGranules<<3+8) + uint32(rng.Intn(1<<17))&^7 }
	next := Ref(1)
	for range 20000 {
		switch op := rng.Intn(3); {
		case op == 0 || len(model) == 0:
			b := largeBlock{size(), next}
			next++
			m.freePush(b.size, b.ref)
			model = append(model, b)
		case op == 1:
			sz := model[rng.Intn(len(model))].size
			if rng.Intn(2) == 0 {
				sz = size()
			}
			ref, ok := m.freePopExact(sz)
			i := slices.IndexFunc(model, func(b largeBlock) bool { return b.size == sz })
			if ok != (i >= 0) {
				t.Fatalf("freePopExact(%d) = %v, model has one: %v", sz, ok, i >= 0)
			}
			if ok {
				j := slices.Index(model, largeBlock{sz, ref})
				if j < 0 {
					t.Fatalf("freePopExact(%d) took %d, not a free block of that size", sz, ref)
				}
				model = slices.Delete(model, j, j+1)
			}
		default:
			min := uint32(rng.Intn(1 << 17))
			best := -1
			for i, b := range model {
				if b.size >= min && (best < 0 || b.size < model[best].size) {
					best = i
				}
			}
			sz, ref, ok := m.bestFitTake(min)
			if ok != (best >= 0) {
				t.Fatalf("bestFitTake(%d) = %v, model fits: %v", min, ok, best >= 0)
			}
			if !ok {
				continue
			}
			bc := largeClass(model[best].size)
			own := min > smallGranules<<3 && largeClass(min) == bc
			if sz < min || largeClass(sz) != bc || own && sz != model[best].size {
				t.Fatalf("bestFitTake(%d) took %d bytes, the best fit is %d", min, sz, model[best].size)
			}
			j := slices.Index(model, largeBlock{sz, ref})
			if j < 0 {
				t.Fatalf("bestFitTake(%d) took %d/%d, not a free block", min, ref, sz)
			}
			model = slices.Delete(model, j, j+1)
		}
		n := 0
		for c, lst := range m.freeLarge {
			n += len(lst)
			if (len(lst) != 0) != (m.largeBits[c>>6]&(1<<(c&63)) != 0) {
				t.Fatalf("class %d holds %d blocks, bit %v", c, len(lst), m.largeBits[c>>6]&(1<<(c&63)) != 0)
			}
		}
		if n != len(model) {
			t.Fatalf("freeLarge holds %d blocks, the model %d", n, len(model))
		}
	}
}
