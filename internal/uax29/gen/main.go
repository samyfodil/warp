// Command gen reads the Unicode 17.0.0 UCD files and emits tables.go: the code-point property tables
// UAX #29 (Unicode Text Segmentation) needs to place grapheme cluster, word and sentence boundaries.
// Run from the repo root:
//
//	go run ./internal/uax29/gen -ucd /tmp/ucd17 -o internal/uax29/tables.go
//
// The UCD files come from https://www.unicode.org/Public/17.0.0/ucd/ — specifically
// auxiliary/GraphemeBreakProperty.txt, auxiliary/WordBreakProperty.txt,
// auxiliary/SentenceBreakProperty.txt, emoji/emoji-data.txt (Extended_Pictographic) and
// DerivedCoreProperties.txt (Indic_Conjunct_Break, for GB9c). This is committed-output codegen (like
// Go's own unicode tables); rerun only to bump the Unicode version. The output is a pure function of the inputs: every table is
// emitted from a sorted, coalesced range list, so a rerun on the same UCD is byte-identical.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// rng is one [lo,hi] code-point range carrying a property class ordinal.
type rng struct {
	lo, hi rune
	val    int
}

func hexRune(s string) rune {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 16, 32)
	if err != nil {
		panic(fmt.Sprintf("bad code point %q: %v", s, err))
	}
	return rune(v)
}

// parseUCD reads a semicolon-delimited UCD file and calls fn(lo, hi, fields) for each data line.
// fields are the `;`-separated columns after the code-point column, trimmed, with the trailing
// ` # comment` already removed (emoji-data.txt writes "Extended_Pictographic# E0.6" with no space,
// so the comment must come off before the split).
func parseUCD(path string, fn func(lo, hi rune, fields []string)) {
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
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		cols := strings.Split(line, ";")
		cp := strings.TrimSpace(cols[0])
		var lo, hi rune
		if dd := strings.Index(cp, ".."); dd >= 0 {
			lo, hi = hexRune(cp[:dd]), hexRune(cp[dd+2:])
		} else {
			lo = hexRune(cp)
			hi = lo
		}
		fields := make([]string, 0, len(cols)-1)
		for _, c := range cols[1:] {
			fields = append(fields, strings.TrimSpace(c))
		}
		fn(lo, hi, fields)
	}
	if err := sc.Err(); err != nil {
		panic(err)
	}
}

// collect reads path and keeps the ranges whose column `col` names a class in `names`, mapping each to
// its ordinal (index in names, +1 — ordinal 0 is reserved for the "Other"/absent default).
func collect(path string, col int, names []string) []rng {
	ord := map[string]int{}
	for i, n := range names {
		ord[n] = i + 1
	}
	var out []rng
	parseUCD(path, func(lo, hi rune, fields []string) {
		if col >= len(fields) {
			return
		}
		v, ok := ord[fields[col]]
		if !ok {
			return
		}
		out = append(out, rng{lo, hi, v})
	})
	return normalize(out)
}

// normalize sorts by lo and coalesces adjacent/overlapping ranges that carry the same class, so the
// emitted table is canonical regardless of the order the UCD happened to list the blocks in.
func normalize(in []rng) []rng {
	sort.Slice(in, func(i, j int) bool {
		if in[i].lo != in[j].lo {
			return in[i].lo < in[j].lo
		}
		return in[i].hi < in[j].hi
	})
	out := in[:0]
	for _, r := range in {
		if n := len(out); n > 0 && out[n-1].val == r.val && r.lo <= out[n-1].hi+1 {
			if r.hi > out[n-1].hi {
				out[n-1].hi = r.hi
			}
			continue
		}
		out = append(out, r)
	}
	// A code point must not carry two classes in one table; the UCD guarantees this, assert it.
	for i := 1; i < len(out); i++ {
		if out[i].lo <= out[i-1].hi {
			panic(fmt.Sprintf("overlapping ranges %04X..%04X and %04X..%04X", out[i-1].lo, out[i-1].hi, out[i].lo, out[i].hi))
		}
	}
	return out
}

// emit writes one table as a sorted []segRange literal.
func emit(b *strings.Builder, name, doc string, rs []rng, constName func(int) string) {
	fmt.Fprintf(b, "\n// %s\nvar %s = []segRange{\n", doc, name)
	for _, r := range rs {
		fmt.Fprintf(b, "\t{0x%04X, 0x%04X, %s},\n", r.lo, r.hi, constName(r.val))
	}
	b.WriteString("}\n")
}

// consts writes the class ordinal constants for one property, in table order.
func consts(b *strings.Builder, doc, typ string, names []string) {
	fmt.Fprintf(b, "\n// %s\nconst (\n", doc)
	fmt.Fprintf(b, "\t%s %s = iota\n", names[0], typ)
	for _, n := range names[1:] {
		fmt.Fprintf(b, "\t%s\n", n)
	}
	b.WriteString(")\n")
}

func main() {
	ucd := flag.String("ucd", "", "directory holding the unpacked UCD (auxiliary/, emoji/, DerivedCoreProperties.txt)")
	out := flag.String("o", "", "output .go file")
	flag.Parse()
	if *ucd == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: gen -ucd <dir> -o <file.go>")
		os.Exit(2)
	}
	p := func(parts ...string) string { return filepath.Join(append([]string{*ucd}, parts...)...) }

	// Property value names, in the order the generated Go constants declare them. Ordinal 0 in each
	// table is the property's default ("Other"/"None"), which is never emitted as a range.
	gcbNames := []string{"CR", "LF", "Control", "Extend", "ZWJ", "Regional_Indicator", "Prepend", "SpacingMark", "L", "V", "T", "LV", "LVT"}
	wbNames := []string{"CR", "LF", "Newline", "Extend", "ZWJ", "Regional_Indicator", "Format", "Katakana", "Hebrew_Letter", "ALetter", "Single_Quote", "Double_Quote", "MidNumLet", "MidLetter", "MidNum", "Numeric", "ExtendNumLet", "WSegSpace"}
	sbNames := []string{"CR", "LF", "Sep", "Format", "Sp", "Lower", "Upper", "OLetter", "Numeric", "ATerm", "SContinue", "STerm", "Close", "Extend"}
	incbNames := []string{"Consonant", "Extend", "Linker"}

	goIdent := func(prefix string, names []string) []string {
		ids := make([]string, 0, len(names)+1)
		ids = append(ids, prefix+"Other")
		for _, n := range names {
			ids = append(ids, prefix+strings.ReplaceAll(n, "_", ""))
		}
		return ids
	}
	gcbIDs := goIdent("gcb", gcbNames)
	wbIDs := goIdent("wb", wbNames)
	sbIDs := goIdent("sb", sbNames)
	incbIDs := []string{"incbNone", "incbConsonant", "incbExtend", "incbLinker"}

	gcb := collect(p("auxiliary", "GraphemeBreakProperty.txt"), 0, gcbNames)
	wb := collect(p("auxiliary", "WordBreakProperty.txt"), 0, wbNames)
	sb := collect(p("auxiliary", "SentenceBreakProperty.txt"), 0, sbNames)
	// emoji-data.txt lists several binary properties in one file; keep only Extended_Pictographic.
	extPict := collect(p("emoji", "emoji-data.txt"), 0, []string{"Extended_Pictographic"})
	// DerivedCoreProperties.txt writes InCB as "cp ; InCB ; <Value>" — the class is in column 1.
	var incbRaw []rng
	parseUCD(p("DerivedCoreProperties.txt"), func(lo, hi rune, fields []string) {
		if len(fields) < 2 || fields[0] != "InCB" {
			return
		}
		for i, n := range incbNames {
			if fields[1] == n {
				incbRaw = append(incbRaw, rng{lo, hi, i + 1})
			}
		}
	})
	incb := normalize(incbRaw)

	var b strings.Builder
	b.WriteString("// Code generated by internal/uax29/gen from the Unicode 17.0.0 UCD. DO NOT EDIT.\n\npackage uax29\n")
	b.WriteString("\n// segRange is one inclusive code-point range carrying a UAX #29 property class ordinal.\n")
	b.WriteString("type segRange struct {\n\tlo, hi rune\n\tval    uint8\n}\n")

	consts(&b, "Grapheme_Cluster_Break property values (UAX #29 Table 2).", "uint8", gcbIDs)
	consts(&b, "Word_Break property values (UAX #29 Table 3).", "uint8", wbIDs)
	consts(&b, "Sentence_Break property values (UAX #29 Table 4).", "uint8", sbIDs)
	consts(&b, "Indic_Conjunct_Break property values (used by GB9c).", "uint8", incbIDs)

	emit(&b, "gcbTable", "Grapheme_Cluster_Break, from auxiliary/GraphemeBreakProperty.txt.", gcb, func(v int) string { return gcbIDs[v] })
	emit(&b, "wbTable", "Word_Break, from auxiliary/WordBreakProperty.txt.", wb, func(v int) string { return wbIDs[v] })
	emit(&b, "sbTable", "Sentence_Break, from auxiliary/SentenceBreakProperty.txt.", sb, func(v int) string { return sbIDs[v] })
	emit(&b, "incbTable", "Indic_Conjunct_Break, from DerivedCoreProperties.txt.", incb, func(v int) string { return incbIDs[v] })
	emit(&b, "extPictTable", "Extended_Pictographic, from emoji/emoji-data.txt (val is always 1).", extPict, func(int) string { return "1" })

	if err := os.WriteFile(*out, []byte(b.String()), 0o644); err != nil {
		panic(err)
	}
	fmt.Fprintf(os.Stderr, "wrote %s: gcb=%d wb=%d sb=%d incb=%d extpict=%d\n", *out, len(gcb), len(wb), len(sb), len(incb), len(extPict))
}
