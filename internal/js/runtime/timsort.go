package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/value"
)

// timSort is V8's TimSort (third_party/v8/builtins/array-sort.tq), which Array.prototype.sort and
// toSorted run over the elements that are not undefined: it asks less(x, y), a comparator's or the
// default comparison's x < y, for the pairs V8 asks for, in V8's order, so a comparator or a ToString
// sees the calls it sees in V8. less panics with sortAbort to stop the sort (sortPolled).
type timSort struct {
	a         []value.Value
	tmp       []value.Value
	runs      []sortRun
	minGallop int
	less      func(x, y value.Value) bool
}

type sortRun struct{ base, length int }

const (
	minGallopWins = 7  // kMinGallopWins
	sortTempSize  = 32 // kSortStateTempSize
)

// sortTimSort sorts a in place with less as V8's ArrayTimSortImpl does, or, for Array.prototype.sort
// (insertSmall) of fewer than 8 elements, as V8's ArrayTimSort does: by binary insertion alone.
func sortTimSort(a []value.Value, less func(x, y value.Value) bool, insertSmall bool) {
	s := timSort{a: a, minGallop: minGallopWins, less: less}
	n := len(a)
	if insertSmall && n < 8 {
		s.binaryInsertionSort(0, 0, n)
		return
	}
	if n < 2 {
		return
	}
	minRun := minRunLength(n)
	for low, remaining := 0, n; remaining != 0; {
		run := s.countAndMakeRun(low, low+remaining)
		if run < minRun {
			forced := min(minRun, remaining)
			s.binaryInsertionSort(low, low+run, low+forced)
			run = forced
		}
		s.runs = append(s.runs, sortRun{low, run})
		s.mergeCollapse()
		low += run
		remaining -= run
	}
	s.mergeForceCollapse()
}

// minRunLength is ComputeMinRunLength: n itself below 64, else a length in [32, 64] for which n /
// length is a power of two or just under one.
func minRunLength(n int) int {
	r := 0
	for n >= 64 {
		r |= n & 1
		n >>= 1
	}
	return n + r
}

// binaryInsertionSort sorts a[low:high], of which a[low:start] is sorted, inserting each element at
// the place a binary search finds, after its equals.
func (s *timSort) binaryInsertionSort(low, start, high int) {
	a := s.a
	if low == start {
		start++
	}
	for ; start < high; start++ {
		left, right := low, start
		pivot := a[right]
		for left < right {
			mid := left + (right-left)>>1
			if s.less(pivot, a[mid]) {
				right = mid
			} else {
				left = mid + 1
			}
		}
		copy(a[left+1:start+1], a[left:start])
		a[left] = pivot
	}
}

// countAndMakeRun is the length of the run at a[low:high]: the longest ascending sequence there, or
// the longest strictly descending one, which it reverses.
func (s *timSort) countAndMakeRun(low, high int) int {
	a := s.a
	next := low + 1
	if next == high {
		return 1
	}
	run := 2
	desc := s.less(a[next], a[next-1])
	prev := a[next]
	for i := next + 1; i < high; i++ {
		cur := a[i]
		if s.less(cur, prev) != desc {
			break
		}
		prev = cur
		run++
	}
	if desc {
		slices.Reverse(a[low : low+run])
	}
	return run
}

// runInvariant reports whether the runs below run n keep TimSort's invariant: each longer than the
// two above it together.
func (s *timSort) runInvariant(n int) bool {
	if n < 2 {
		return true
	}
	return s.runs[n-2].length > s.runs[n-1].length+s.runs[n].length
}

func (s *timSort) mergeCollapse() {
	for len(s.runs) > 1 {
		n := len(s.runs) - 2
		switch {
		case !s.runInvariant(n+1) || !s.runInvariant(n):
			if s.runs[n-1].length < s.runs[n+1].length {
				n--
			}
			s.mergeAt(n)
		case s.runs[n].length <= s.runs[n+1].length:
			s.mergeAt(n)
		default:
			return
		}
	}
}

func (s *timSort) mergeForceCollapse() {
	for len(s.runs) > 1 {
		n := len(s.runs) - 2
		if n > 0 && s.runs[n-1].length < s.runs[n+1].length {
			n--
		}
		s.mergeAt(n)
	}
}

// mergeAt merges runs i and i+1.
func (s *timSort) mergeAt(i int) {
	a := s.a
	baseA, lenA := s.runs[i].base, s.runs[i].length
	baseB, lenB := s.runs[i+1].base, s.runs[i+1].length
	s.runs[i].length = lenA + lenB
	if i == len(s.runs)-3 {
		s.runs[i+1] = s.runs[i+2]
	}
	s.runs = s.runs[:len(s.runs)-1]
	k := s.gallopRight(a, a[baseB], baseA, lenA, 0)
	baseA += k
	lenA -= k
	if lenA == 0 {
		return
	}
	lenB = s.gallopLeft(a, a[baseA+lenA-1], baseB, lenB, lenB-1)
	if lenB == 0 {
		return
	}
	if lenA <= lenB {
		s.mergeLow(baseA, lenA, baseB, lenB)
	} else {
		s.mergeHigh(baseA, lenA, baseB, lenB)
	}
}

// gallopLeft is where key goes in the sorted arr[base:base+length], before its equals, searched from
// hint.
func (s *timSort) gallopLeft(arr []value.Value, key value.Value, base, length, hint int) int {
	lastOfs, ofs := 0, 1
	if s.less(arr[base+hint], key) {
		maxOfs := length - hint
		for ofs < maxOfs && s.less(arr[base+hint+ofs], key) {
			lastOfs = ofs
			ofs = ofs<<1 + 1
		}
		ofs = min(ofs, maxOfs)
		lastOfs += hint
		ofs += hint
	} else {
		maxOfs := hint + 1
		for ofs < maxOfs && !s.less(arr[base+hint-ofs], key) {
			lastOfs = ofs
			ofs = ofs<<1 + 1
		}
		ofs = min(ofs, maxOfs)
		lastOfs, ofs = hint-ofs, hint-lastOfs
	}
	for lastOfs++; lastOfs < ofs; {
		m := lastOfs + (ofs-lastOfs)>>1
		if s.less(arr[base+m], key) {
			lastOfs = m + 1
		} else {
			ofs = m
		}
	}
	return ofs
}

// gallopRight is where key goes in the sorted arr[base:base+length], after its equals, searched from
// hint.
func (s *timSort) gallopRight(arr []value.Value, key value.Value, base, length, hint int) int {
	lastOfs, ofs := 0, 1
	if s.less(key, arr[base+hint]) {
		maxOfs := hint + 1
		for ofs < maxOfs && s.less(key, arr[base+hint-ofs]) {
			lastOfs = ofs
			ofs = ofs<<1 + 1
		}
		ofs = min(ofs, maxOfs)
		lastOfs, ofs = hint-ofs, hint-lastOfs
	} else {
		maxOfs := length - hint
		for ofs < maxOfs && !s.less(key, arr[base+hint+ofs]) {
			lastOfs = ofs
			ofs = ofs<<1 + 1
		}
		ofs = min(ofs, maxOfs)
		lastOfs += hint
		ofs += hint
	}
	for lastOfs++; lastOfs < ofs; {
		m := lastOfs + (ofs-lastOfs)>>1
		if s.less(key, arr[base+m]) {
			ofs = m
		} else {
			lastOfs = m + 1
		}
	}
	return ofs
}

// temp is the merge buffer, n long.
func (s *timSort) temp(n int) []value.Value {
	if cap(s.tmp) < n {
		s.tmp = make([]value.Value, max(n, sortTempSize))
	}
	return s.tmp[:n]
}

// mergeLow merges the adjacent runs a[baseA:baseA+lenA] and a[baseB:baseB+lenB], lenA <= lenB, from
// the left, run A in the buffer.
func (s *timSort) mergeLow(baseA, lenA, baseB, lenB int) {
	a := s.a
	tmp := s.temp(lenA)
	copy(tmp, a[baseA:baseA+lenA])
	dest, cursorTemp, cursorB := baseA, 0, baseB
	var minGallop int
	a[dest] = a[cursorB]
	dest++
	cursorB++
	if lenB--; lenB == 0 {
		goto succeed
	}
	if lenA == 1 {
		goto copyB
	}
	minGallop = s.minGallop
	for {
		winsA, winsB := 0, 0
		for {
			if s.less(a[cursorB], tmp[cursorTemp]) {
				a[dest] = a[cursorB]
				dest++
				cursorB++
				winsB++
				lenB--
				winsA = 0
				if lenB == 0 {
					goto succeed
				}
				if winsB >= minGallop {
					break
				}
			} else {
				a[dest] = tmp[cursorTemp]
				dest++
				cursorTemp++
				winsA++
				lenA--
				winsB = 0
				if lenA == 1 {
					goto copyB
				}
				if winsA >= minGallop {
					break
				}
			}
		}
		minGallop++
		for first := true; winsA >= minGallopWins || winsB >= minGallopWins || first; first = false {
			minGallop = max(1, minGallop-1)
			s.minGallop = minGallop
			winsA = s.gallopRight(tmp, a[cursorB], cursorTemp, lenA, 0)
			if winsA > 0 {
				copy(a[dest:dest+winsA], tmp[cursorTemp:cursorTemp+winsA])
				dest += winsA
				cursorTemp += winsA
				lenA -= winsA
				if lenA == 1 {
					goto copyB
				}
				if lenA == 0 {
					goto succeed
				}
			}
			a[dest] = a[cursorB]
			dest++
			cursorB++
			if lenB--; lenB == 0 {
				goto succeed
			}
			winsB = s.gallopLeft(a, tmp[cursorTemp], cursorB, lenB, 0)
			if winsB > 0 {
				copy(a[dest:dest+winsB], a[cursorB:cursorB+winsB])
				dest += winsB
				cursorB += winsB
				lenB -= winsB
				if lenB == 0 {
					goto succeed
				}
			}
			a[dest] = tmp[cursorTemp]
			dest++
			cursorTemp++
			if lenA--; lenA == 1 {
				goto copyB
			}
		}
		minGallop++
		s.minGallop = minGallop
	}
succeed:
	if lenA > 0 {
		copy(a[dest:dest+lenA], tmp[cursorTemp:cursorTemp+lenA])
	}
	return
copyB:
	copy(a[dest:dest+lenB], a[cursorB:cursorB+lenB])
	a[dest+lenB] = tmp[cursorTemp]
}

// mergeHigh is mergeLow for lenA > lenB: from the right, run B in the buffer.
func (s *timSort) mergeHigh(baseA, lenA, baseB, lenB int) {
	a := s.a
	tmp := s.temp(lenB)
	copy(tmp, a[baseB:baseB+lenB])
	dest, cursorTemp, cursorA := baseB+lenB-1, lenB-1, baseA+lenA-1
	var minGallop int
	a[dest] = a[cursorA]
	dest--
	cursorA--
	if lenA--; lenA == 0 {
		goto succeed
	}
	if lenB == 1 {
		goto copyA
	}
	minGallop = s.minGallop
	for {
		winsA, winsB := 0, 0
		for {
			if s.less(tmp[cursorTemp], a[cursorA]) {
				a[dest] = a[cursorA]
				dest--
				cursorA--
				winsA++
				lenA--
				winsB = 0
				if lenA == 0 {
					goto succeed
				}
				if winsA >= minGallop {
					break
				}
			} else {
				a[dest] = tmp[cursorTemp]
				dest--
				cursorTemp--
				winsB++
				lenB--
				winsA = 0
				if lenB == 1 {
					goto copyA
				}
				if winsB >= minGallop {
					break
				}
			}
		}
		minGallop++
		for first := true; winsA >= minGallopWins || winsB >= minGallopWins || first; first = false {
			minGallop = max(1, minGallop-1)
			s.minGallop = minGallop
			winsA = lenA - s.gallopRight(a, tmp[cursorTemp], baseA, lenA, lenA-1)
			if winsA > 0 {
				dest -= winsA
				cursorA -= winsA
				copy(a[dest+1:dest+1+winsA], a[cursorA+1:cursorA+1+winsA])
				lenA -= winsA
				if lenA == 0 {
					goto succeed
				}
			}
			a[dest] = tmp[cursorTemp]
			dest--
			cursorTemp--
			if lenB--; lenB == 1 {
				goto copyA
			}
			winsB = lenB - s.gallopLeft(tmp, a[cursorA], 0, lenB, lenB-1)
			if winsB > 0 {
				dest -= winsB
				cursorTemp -= winsB
				copy(a[dest+1:dest+1+winsB], tmp[cursorTemp+1:cursorTemp+1+winsB])
				lenB -= winsB
				if lenB == 1 {
					goto copyA
				}
				if lenB == 0 {
					goto succeed
				}
			}
			a[dest] = a[cursorA]
			dest--
			cursorA--
			if lenA--; lenA == 0 {
				goto succeed
			}
		}
		minGallop++
		s.minGallop = minGallop
	}
succeed:
	if lenB > 0 {
		copy(a[dest-(lenB-1):dest+1], tmp[:lenB])
	}
	return
copyA:
	dest -= lenA
	cursorA -= lenA
	copy(a[dest+1:dest+1+lenA], a[cursorA+1:cursorA+1+lenA])
	a[dest] = tmp[cursorTemp]
}
