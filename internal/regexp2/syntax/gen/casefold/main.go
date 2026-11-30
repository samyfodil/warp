// Command casefold reads the Unicode 17.0.0 UCD and emits casefold_tables.go: the two character
// mappings ECMAScript's Canonicalize (22.2.2.7.3) is defined in terms of.
//
//	scfRanges       simple case folding — CaseFolding.txt lines with status C (common) or S (simple).
//	                This is Canonicalize for a `u`/`v` pattern with `i`.
//	ecmaUpperRanges the NON-unicode Canonicalize, fully precomputed: toUppercase(ch) under the Unicode
//	                Default Case Conversion (SpecialCasing.txt's unconditional entries, else
//	                UnicodeData.txt field 12), but only where the result is a single UTF-16 code unit
//	                and the "a non-ASCII character never canonicalizes to an ASCII one" rule (step 6)
//	                does not veto it. Astral characters are absent by construction: their uppercase is
//	                a code point, i.e. two UTF-16 code units, so step 4 returns them unchanged.
//
// Run from the repo root:
//
//	B=https://www.unicode.org/Public/17.0.0/ucd
//	mkdir -p /tmp/ucd17
//	for f in CaseFolding.txt UnicodeData.txt SpecialCasing.txt; do curl -sSo /tmp/ucd17/$f $B/$f; done
//	go run ./internal/regexp2/syntax/gen/casefold -ucd /tmp/ucd17 \
//	  -o internal/regexp2/syntax/casefold_tables.go
//
// Committed-output codegen, like internal/regexp2/syntax/gen: the generated file is checked in and the
// output is deterministic (every loop walks code points in ascending order).
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// parseUCD reads a semicolon-separated UCD file, calling fn with the trimmed columns of each data
// line (comments and blank lines skipped).
func parseUCD(path string, fn func(cols []string)) {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		cols := strings.Split(line, ";")
		for i := range cols {
			cols[i] = strings.TrimSpace(cols[i])
		}
		fn(cols)
	}
	if err := sc.Err(); err != nil {
		panic(err)
	}
}

func hexRune(s string) rune {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 16, 32)
	if err != nil {
		panic(err)
	}
	return rune(v)
}

// hexRunes parses a space-separated code point list ("0073 0073").
func hexRunes(s string) []rune {
	var out []rune
	for _, f := range strings.Fields(s) {
		out = append(out, hexRune(f))
	}
	return out
}

// utf16Len is how many UTF-16 code units a code point sequence occupies.
func utf16Len(rs []rune) int {
	n := 0
	for _, r := range rs {
		n++
		if r > 0xFFFF {
			n++
		}
	}
	return n
}

func main() {
	ucd := flag.String("ucd", "/tmp/ucd17", "directory holding the UCD text files")
	out := flag.String("o", "internal/regexp2/syntax/casefold_tables.go", "output Go file")
	flag.Parse()

	// --- simple case folding: CaseFolding.txt status C and S -------------------------------------
	scf := map[rune]rune{}
	parseUCD(filepath.Join(*ucd, "CaseFolding.txt"), func(cols []string) {
		if len(cols) < 3 {
			return
		}
		switch cols[1] {
		case "C", "S":
			// C and S never share a code point, and both map to exactly one code point.
			m := hexRunes(cols[2])
			if len(m) != 1 {
				panic("CaseFolding " + cols[0] + " status " + cols[1] + " is not a single code point")
			}
			scf[hexRune(cols[0])] = m[0]
		}
	})

	// --- full uppercase: SpecialCasing.txt (unconditional) over UnicodeData.txt field 12 ----------
	upper := map[rune][]rune{}
	parseUCD(filepath.Join(*ucd, "UnicodeData.txt"), func(cols []string) {
		if len(cols) < 13 || cols[12] == "" {
			return
		}
		upper[hexRune(cols[0])] = hexRunes(cols[12])
	})
	parseUCD(filepath.Join(*ucd, "SpecialCasing.txt"), func(cols []string) {
		// cols: code; lower; title; upper; [condition]. A conditional entry (5th column present) is
		// language- or context-sensitive and is NOT part of the Default Case Conversion of a single
		// character in isolation, which is all Canonicalize ever asks for.
		if len(cols) < 4 || (len(cols) >= 5 && cols[4] != "") {
			return
		}
		upper[hexRune(cols[0])] = hexRunes(cols[3])
	})

	// ecmaUpper is Canonicalize with rer.[[Unicode]] false, precomputed (steps 3-7 of 22.2.2.7.3).
	ecmaUpper := map[rune]rune{}
	for ch, u := range upper {
		if ch > 0xFFFF {
			continue // its uppercase is a code point = two code units, so step 4 returns ch
		}
		if utf16Len(u) != 1 {
			continue // step 4: "u does not consist of a single code unit"
		}
		cu := u[0]
		if ch >= 128 && cu < 128 {
			continue // step 6
		}
		if cu != ch {
			ecmaUpper[ch] = cu
		}
	}

	// Canonicalize must be idempotent: this engine canonicalizes the PATTERN at compile time and the
	// SUBJECT at match time, so a canonical value must be a fixed point — otherwise a set that keeps
	// its pre-image members could be hit by a canonicalized subject character.
	for _, m := range []map[rune]rune{scf, ecmaUpper} {
		for _, v := range m {
			if w, ok := m[v]; ok {
				panic(fmt.Sprintf("case map is not idempotent: %04X -> %04X -> %04X", v, v, w))
			}
		}
	}

	var b strings.Builder
	fmt.Fprint(&b, `// Code generated by gen/casefold from Unicode 17.0.0 UCD. DO NOT EDIT.

package syntax

// caseMapRange is a run of code points lo, lo+stride, lo+2*stride, ..., hi that every map to
// themselves plus delta. Code points inside [lo,hi] that are not on the stride are unmapped. The
// alternating upper/lower blocks that dominate the Latin Extended and Cyrillic ranges collapse to one
// entry each under this encoding.
type caseMapRange struct{ lo, hi, stride, delta rune }

`)
	emit(&b, "scfRanges", "scfRanges is simple case folding: the CaseFolding.txt mappings with status C\n"+
		"// (common) or S (simple), i.e. Canonicalize for a `u` or `v` pattern with `i`.", scf)
	emit(&b, "ecmaUpperRanges", "ecmaUpperRanges is Canonicalize for a NON-unicode pattern with `i`, precomputed:\n"+
		"// toUppercase(ch) where that is a single UTF-16 code unit and does not promote a non-ASCII\n"+
		"// character to an ASCII one. It is BMP-only — see gen/casefold.", ecmaUpper)

	src, err := format.Source([]byte(b.String()))
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(*out, src, 0o644); err != nil {
		panic(err)
	}
	fmt.Fprintf(os.Stderr, "%s: %d scf entries, %d ecmaUpper entries\n", *out, len(scf), len(ecmaUpper))
}

// emit run-length-encodes m into caseMapRange entries and writes the table.
func emit(b *strings.Builder, name, doc string, m map[rune]rune) {
	keys := make([]rune, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortRunes(keys)

	type run struct{ lo, hi, stride, delta rune }
	var runs []run
	for i := 0; i < len(keys); {
		lo := keys[i]
		delta := m[lo] - lo
		// Find the longest arithmetic progression from lo sharing one delta. Try the two strides that
		// actually occur (1 for solid blocks like A-Z, 2 for the alternating Latin Extended pairs) and
		// keep the one that covers more code points.
		best := run{lo: lo, hi: lo, stride: 1, delta: delta}
		bestN := 1
		for _, stride := range []rune{1, 2} {
			n, last := 1, lo
			for j := i + 1; j < len(keys); j++ {
				if keys[j] != last+stride || m[keys[j]]-keys[j] != delta {
					break
				}
				last = keys[j]
				n++
			}
			if n > bestN {
				best, bestN = run{lo: lo, hi: last, stride: stride, delta: delta}, n
			}
		}
		runs = append(runs, best)
		i += bestN
	}

	fmt.Fprintf(b, "// %s\nvar %s = []caseMapRange{\n", doc, name)
	for _, r := range runs {
		fmt.Fprintf(b, "\t{0x%04X, 0x%04X, %d, %d},\n", r.lo, r.hi, r.stride, r.delta)
	}
	fmt.Fprint(b, "}\n\n")
}

func sortRunes(rs []rune) {
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && rs[j] < rs[j-1]; j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
}
