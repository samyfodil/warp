package unicodedb

import (
	"sort"
	"strings"
	"sync"
)

// Normalization as CPython's unicodedata.normalize (UAX #15): full decomposition (canonical, or
// compatibility for the K forms), canonical ordering, then for the C forms canonical composition,
// which skips the composition exclusions; Hangul syllables decompose and compose algorithmically.

var (
	compOnce sync.Once
	compose  map[[2]rune]rune
)

func loadCompose() {
	compose = map[[2]rune]rune{}
	for r := rune(0); r < 0x110000; r++ {
		d := Decomposition(r)
		if d == "" || d[0] == '<' || has(r, fCompExclusion) {
			continue
		}
		rs := hexRunes(d)
		if len(rs) == 2 {
			compose[[2]rune{rs[0], rs[1]}] = r
		}
	}
}

// decompose appends r's full decomposition to out.
func decompose(out []rune, r rune, compat bool) []rune {
	if r >= sBase && r < sBase+sCount {
		s := r - sBase
		out = append(out, lBase+s/nCount, vBase+s%nCount/tCount)
		if t := s % tCount; t != 0 {
			out = append(out, tBase+t)
		}
		return out
	}
	d := Decomposition(r)
	if d == "" || d[0] == '<' && !compat {
		return append(out, r)
	}
	if d[0] == '<' {
		d = d[strings.IndexByte(d, '>')+1:]
	}
	for _, c := range hexRunes(d) {
		out = decompose(out, c, compat)
	}
	return out
}

// Normalize is unicodedata.normalize(form, s) on s's code points; ok false for an unknown form.
func Normalize(form string, s []rune) ([]rune, bool) {
	var compat, comp bool
	switch form {
	case "NFC":
		comp = true
	case "NFKC":
		comp, compat = true, true
	case "NFD":
	case "NFKD":
		compat = true
	default:
		return nil, false
	}
	var out []rune
	for _, r := range s {
		out = decompose(out, r, compat)
	}
	return finish(out, comp), true
}

// finish orders a decomposition canonically and, for the C forms, composes it.
func finish(out []rune, comp bool) []rune {
	// Canonical ordering: a stable sort of each run of non-starters by combining class.
	for i := 0; i < len(out); {
		if Combining(out[i]) == 0 {
			i++
			continue
		}
		j := i
		for j < len(out) && Combining(out[j]) != 0 {
			j++
		}
		run := out[i:j]
		sort.SliceStable(run, func(a, b int) bool { return Combining(run[a]) < Combining(run[b]) })
		i = j
	}
	if !comp || len(out) == 0 {
		return out
	}
	compOnce.Do(loadCompose)
	res := out[:0:0]
	starter, last := -1, -1
	for _, r := range out {
		ccc := Combining(r)
		if starter >= 0 && (last < ccc || last == 0 && len(res)-1 == starter) {
			if c, ok := composePair(res[starter], r); ok {
				res[starter] = c
				continue
			}
		}
		if ccc == 0 {
			starter = len(res)
			last = 0
		} else {
			last = ccc
		}
		res = append(res, r)
	}
	return res
}

func composePair(a, b rune) (rune, bool) {
	if a >= lBase && a < lBase+lCount && b >= vBase && b < vBase+vCount {
		return sBase + ((a-lBase)*vCount+(b-vBase))*tCount, true
	}
	if a >= sBase && a < sBase+sCount && (a-sBase)%tCount == 0 && b > tBase && b < tBase+tCount {
		return a + (b - tBase), true
	}
	c, ok := compose[[2]rune{a, b}]
	return c, ok
}

// Old is ucd_3_2_0's record of r where it differs from the current version's: category,
// bidirectional, combining, east_asian_width, mirrored, decomposition, decimal, digit, numeric; ok
// false where it does not differ. unassigned reports a code point 3.2.0 had not assigned.
func Old(r rune) (rec [9]string, unassigned, ok bool) {
	i := sort.Search(len(oldUnassigned), func(i int) bool { return oldUnassigned[i][1] >= int(r) })
	if i < len(oldUnassigned) && oldUnassigned[i][0] <= int(r) {
		return [9]string{"Cn", "", "0", "N", "0", "", "-1", "-1", ""}, true, true
	}
	rec, ok = oldRecords[r]
	return rec, ok && rec[0] == "Cn" && Category(r) != "Cn", ok
}

// NormalizeOld is ucd_3_2_0.normalize: as Normalize, but a code point 3.2.0 had not assigned does
// not decompose and the decompositions corrected since decompose as 3.2.0 had them; ordering and
// composition use the current data, as unicodedata.c does.
func NormalizeOld(form string, s []rune) ([]rune, bool) {
	var compat, comp bool
	switch form {
	case "NFC":
		comp = true
	case "NFKC":
		comp, compat = true, true
	case "NFD":
	case "NFKD":
		compat = true
	default:
		return nil, false
	}
	var out []rune
	var dec func(r rune)
	dec = func(r rune) {
		if v, ok := oldDecompositions[r]; ok {
			dec(v)
			return
		}
		if _, unassigned, _ := Old(r); unassigned {
			out = append(out, r)
			return
		}
		if r >= sBase && r < sBase+sCount {
			out = decompose(out, r, compat)
			return
		}
		d := Decomposition(r)
		if d == "" || d[0] == '<' && !compat {
			out = append(out, r)
			return
		}
		if d[0] == '<' {
			d = d[strings.IndexByte(d, '>')+1:]
		}
		for _, c := range hexRunes(d) {
			dec(c)
		}
	}
	for _, r := range s {
		dec(r)
	}
	return finish(out, comp), true
}
