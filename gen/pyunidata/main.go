// Command gen/pyunidata generates CPython's Unicode database for warp (internal/unicodedb): what
// CPython 3.12's unicodedata and str report for every code point (dump.py prints it, run by the
// CPython given), with the simple upper and title case mappings, Cased and Case_Ignorable, the
// composition exclusions, the name aliases and the named sequences from the UCD files of the same
// version (CPython 3.12's is 15.0.0). CPython is the oracle: the tables reproduce its answers, its
// quirks included (no names for Tangut ideographs).
//
// Regenerate with:
//
//	go run ./gen/pyunidata -python python3.12 -ucd /path/to/ucd-15.0.0 -out internal/unicodedb
//
// where the UCD directory holds UnicodeData.txt, DerivedCoreProperties.txt,
// DerivedNormalizationProps.txt, NameAliases.txt, NamedSequences.txt and NormalizationCorrections.txt.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"flag"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

//go:embed dump.py
var dumpPy string

const (
	numCP = 0x110000
	shift = 7
)

type dbRec struct {
	cat, bidi, eaw string
	ccc            uint8
	mirrored       bool
}

type typeRec struct {
	flags                        uint32
	lower, upper, title, fold    int32 // simple mapping deltas
	extLower, extUpper, extTitle uint16
	extFold                      uint16
	decimal, digit               int8
	numeric                      uint16
}

func main() {
	py := flag.String("python", "python3", "the CPython 3.12 to ask")
	ucd := flag.String("ucd", "", "directory of the UCD files of CPython's Unicode version")
	out := flag.String("out", "internal/unicodedb", "output package directory")
	flag.Parse()
	cmd := exec.Command(*py, "-I", "-c", dumpPy)
	cmd.Stderr = os.Stderr
	dump, err := cmd.Output()
	check(err)
	version, err := exec.Command(*py, "-I", "-c", "import unicodedata; print(unicodedata.unidata_version)").Output()
	check(err)
	cmd = exec.Command(*py, "-I", "-c", dumpPy, "3.2.0")
	cmd.Stderr = os.Stderr
	dump32, err := cmd.Output()
	check(err)

	simpleUpper, simpleTitle := simpleMaps(filepath.Join(*ucd, "UnicodeData.txt"))
	cased := propSet(filepath.Join(*ucd, "DerivedCoreProperties.txt"), "Cased")
	caseIgn := propSet(filepath.Join(*ucd, "DerivedCoreProperties.txt"), "Case_Ignorable")
	exclusion := propSet(filepath.Join(*ucd, "DerivedNormalizationProps.txt"), "Full_Composition_Exclusion")

	var dbs []dbRec
	dbIdx := map[dbRec]int{}
	var types []typeRec
	typeIdx := map[typeRec]int{}
	var exts []string
	extIdx := map[string]int{"": 0}
	exts = append(exts, "")
	var numerics []string
	numIdx := map[string]int{"": 0}
	numerics = append(numerics, "")
	var decomps []string
	decIdx := map[string]int{"": 0}
	decomps = append(decomps, "")
	dbOf := make([]int, numCP)
	typeOf := make([]int, numCP)
	decOf := make([]int, numCP)
	var names bytes.Buffer
	var cjk [][2]int

	ext := func(s string) uint16 {
		if s == "" {
			return 0
		}
		if i, ok := extIdx[s]; ok {
			return uint16(i)
		}
		extIdx[s] = len(exts)
		exts = append(exts, s)
		return uint16(len(exts) - 1)
	}
	sc := bufio.NewScanner(bytes.NewReader(dump))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		cp := hex(f[0])
		ccc, _ := strconv.Atoi(f[3])
		d := dbRec{cat: f[1], bidi: f[2], eaw: f[4], ccc: uint8(ccc), mirrored: f[5] == "1"}
		if _, ok := dbIdx[d]; !ok {
			dbIdx[d] = len(dbs)
			dbs = append(dbs, d)
		}
		dbOf[cp] = dbIdx[d]
		if _, ok := decIdx[f[6]]; !ok {
			decIdx[f[6]] = len(decomps)
			decomps = append(decomps, f[6])
		}
		decOf[cp] = decIdx[f[6]]
		dec, _ := strconv.Atoi(f[7])
		dig, _ := strconv.Atoi(f[8])
		if _, ok := numIdx[f[9]]; !ok {
			numIdx[f[9]] = len(numerics)
			numerics = append(numerics, f[9])
		}
		flags, _ := strconv.Atoi(f[10])
		// str.istitle of one character is titlecase or uppercase; the character's own flag is
		// titlecase alone (category Lt), as makeunicodedata.py sets it.
		flags &^= 1 << 8
		if f[1] == "Lt" {
			flags |= 1 << 8
		}
		if cased[cp] {
			flags |= 1 << 12
		}
		if caseIgn[cp] {
			flags |= 1 << 13
		}
		if exclusion[cp] {
			flags |= 1 << 14
		}
		lower := hex(f[15])
		upper, title := cp, cp
		if u, ok := simpleUpper[cp]; ok {
			upper = u
		}
		if t, ok := simpleTitle[cp]; ok {
			title = t
		} else if _, ok := simpleUpper[cp]; ok {
			title = upper
		}
		// A full mapping is kept only where it is not the simple one.
		full := func(s string, simple int) string {
			if s == "" && simple == cp || s != "" && !strings.Contains(s, " ") && hex(s) == simple {
				return ""
			}
			if s == "" {
				return fmt.Sprintf("%X", cp)
			}
			return s
		}
		t := typeRec{flags: uint32(flags), lower: int32(lower - cp), upper: int32(upper - cp), title: int32(title - cp),
			fold: int32(lower - cp), extLower: ext(full(f[11], lower)), extUpper: ext(full(f[12], upper)),
			extTitle: ext(full(f[13], title)), extFold: ext(full(f[14], lower)), decimal: int8(dec), digit: int8(dig),
			numeric: uint16(numIdx[f[9]])}
		if _, ok := typeIdx[t]; !ok {
			typeIdx[t] = len(types)
			types = append(types, t)
		}
		typeOf[cp] = typeIdx[t]
		name := f[16]
		switch {
		case strings.HasPrefix(name, "CJK UNIFIED IDEOGRAPH-"):
			if n := len(cjk); n > 0 && cjk[n-1][1] == cp-1 {
				cjk[n-1][1] = cp
			} else {
				cjk = append(cjk, [2]int{cp, cp})
			}
		case strings.HasPrefix(name, "HANGUL SYLLABLE "), name == "":
		default:
			fmt.Fprintf(&names, "%X %s\n", cp, name)
		}
	}
	check(sc.Err())
	aliases := aliasLines(filepath.Join(*ucd, "NameAliases.txt"))
	seqs := seqLines(filepath.Join(*ucd, "NamedSequences.txt"))
	names.WriteString("@aliases\n")
	names.WriteString(aliases)
	names.WriteString("@sequences\n")
	names.WriteString(seqs)

	var b strings.Builder
	b.WriteString("// Code generated by gen/pyunidata from CPython's unicodedata; DO NOT EDIT.\n\npackage unicodedb\n\n")
	fmt.Fprintf(&b, "// Version is the Unicode version of the tables, CPython's unicodedata.unidata_version.\nconst Version = %q\n\n", strings.TrimSpace(string(version)))
	cats, bidis, eaws := uniq(dbs, func(d dbRec) string { return d.cat }), uniq(dbs, func(d dbRec) string { return d.bidi }), uniq(dbs, func(d dbRec) string { return d.eaw })
	fmt.Fprintf(&b, "var categoryNames = %#v\n\nvar bidiNames = %#v\n\nvar eawNames = %#v\n\n", cats, bidis, eaws)
	b.WriteString("var dbRecords = [...]dbRecord{\n")
	for _, d := range dbs {
		fmt.Fprintf(&b, "{%d, %d, %d, %d, %v},\n", index(cats, d.cat), index(bidis, d.bidi), index(eaws, d.eaw), d.ccc, d.mirrored)
	}
	b.WriteString("}\n\nvar typeRecords = [...]typeRecord{\n")
	for _, t := range types {
		fmt.Fprintf(&b, "{%d, %d, %d, %d, %d, %d, %d, %d, %d, %d, %d, %d},\n", t.flags, t.lower, t.upper, t.title, t.fold,
			t.extLower, t.extUpper, t.extTitle, t.extFold, t.decimal, t.digit, t.numeric)
	}
	b.WriteString("}\n\n")
	writeIndex(&b, "db", dbOf)
	writeIndex(&b, "type", typeOf)
	writeIndex(&b, "decomp", decOf)
	fmt.Fprintf(&b, "var extCases = %#v\n\nvar numerics = %#v\n\nvar decompositions = %#v\n\n", exts, numerics, decomps)
	fmt.Fprintf(&b, "// unifiedIdeographs are the ranges whose names CPython makes as CJK UNIFIED IDEOGRAPH-XXXX.\nvar unifiedIdeographs = %#v\n", cjk)
	writeOld(&b, dump, dump32)
	writeCorrections(&b, filepath.Join(*ucd, "NormalizationCorrections.txt"))
	src, err := format.Source([]byte(b.String()))
	check(err)
	check(os.WriteFile(filepath.Join(*out, "tables.go"), src, 0o644))
	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	check(err)
	_, err = w.Write(names.Bytes())
	check(err)
	check(w.Close())
	check(os.WriteFile(filepath.Join(*out, "names.gz"), gz.Bytes(), 0o644))
}

// writeOld writes ucd_3_2_0's database where its answers differ from the current version's: the
// ranges of code points 3.2.0 had not assigned (all with the same answers), then each other code point
// whose category, bidirectional, combining, east_asian_width, mirrored, decomposition, decimal,
// digit or numeric differs (unicodedata.c's change records hold the same).
func writeOld(b *strings.Builder, cur, old []byte) {
	cl, ol := strings.Split(string(cur), "\n"), strings.Split(string(old), "\n")
	unassigned := "Cn\t\t0\tN\t0\t\t-1\t-1\t"
	var ranges [][2]int
	var diffs strings.Builder
	for i := range cl {
		if cl[i] == "" {
			continue
		}
		c, o := strings.Split(cl[i], "\t"), strings.Split(ol[i], "\t")
		if strings.Join(c[1:10], "\t") == strings.Join(o[1:10], "\t") {
			continue
		}
		cp := hex(o[0])
		if strings.Join(o[1:10], "\t") == unassigned {
			if n := len(ranges); n > 0 && ranges[n-1][1] == cp-1 {
				ranges[n-1][1] = cp
			} else {
				ranges = append(ranges, [2]int{cp, cp})
			}
			continue
		}
		fmt.Fprintf(&diffs, "0x%s: {%q, %q, %q, %q, %q, %q, %q, %q, %q},\n", o[0], o[1], o[2], o[3], o[4], o[5], o[6], o[7], o[8], o[9])
	}
	fmt.Fprintf(b, "// oldUnassigned are the ranges ucd_3_2_0 had not assigned.\nvar oldUnassigned = %#v\n\n", ranges)
	b.WriteString("// oldRecords are ucd_3_2_0's other answers where they differ: category, bidirectional,\n")
	b.WriteString("// combining, east_asian_width, mirrored, decomposition, decimal, digit, numeric.\n")
	b.WriteString("var oldRecords = map[rune][9]string{\n")
	b.WriteString(diffs.String())
	b.WriteString("}\n\n")
}

// writeCorrections writes the decompositions corrected after Unicode 3.2.0, which ucd_3_2_0
// decomposes to their 3.2.0 value (unicodedata.c's normalization_3_2_0).
func writeCorrections(b *strings.Builder, path string) {
	data, err := os.ReadFile(path)
	check(err)
	b.WriteString("// oldDecompositions are the decompositions corrected after Unicode 3.2.0, as 3.2.0 had them.\n")
	b.WriteString("var oldDecompositions = map[rune]rune{\n")
	for _, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		f := strings.Split(strings.TrimSpace(line), ";")
		if len(f) < 4 || f[3] <= "3.2.0" {
			continue
		}
		fmt.Fprintf(b, "0x%s: 0x%s,\n", f[0], f[1])
	}
	b.WriteString("}\n\n")
}

// writeIndex writes the two-level table of rec, its 256-entry blocks shared where equal.
func writeIndex(b *strings.Builder, name string, rec []int) {
	var blocks [][]int
	seen := map[string]int{}
	var index1 []int
	for i := 0; i < numCP; i += 1 << shift {
		blk := rec[i : i+1<<shift]
		k := fmt.Sprint(blk)
		j, ok := seen[k]
		if !ok {
			j = len(blocks)
			seen[k] = j
			blocks = append(blocks, blk)
		}
		index1 = append(index1, j)
	}
	fmt.Fprintf(b, "var %sIndex1 = [...]uint16{", name)
	for i, v := range index1 {
		if i%32 == 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(b, "%d,", v)
	}
	fmt.Fprintf(b, "}\n\nvar %sIndex2 = [...]uint16{", name)
	n := 0
	for _, blk := range blocks {
		for _, v := range blk {
			if n%32 == 0 {
				b.WriteString("\n")
			}
			n++
			fmt.Fprintf(b, "%d,", v)
		}
	}
	b.WriteString("}\n\n")
}

func simpleMaps(path string) (upper, title map[int]int) {
	upper, title = map[int]int{}, map[int]int{}
	data, err := os.ReadFile(path)
	check(err)
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ";")
		if len(f) < 15 {
			continue
		}
		cp := hex(f[0])
		if f[12] != "" {
			upper[cp] = hex(f[12])
		}
		if f[14] != "" {
			title[cp] = hex(f[14])
		}
	}
	return upper, title
}

// propSet is the code points a derived property file gives property prop.
func propSet(path, prop string) map[int]bool {
	set := map[int]bool{}
	data, err := os.ReadFile(path)
	check(err)
	for _, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		f := strings.Split(line, ";")
		if len(f) < 2 || strings.TrimSpace(f[1]) != prop {
			continue
		}
		lo, hi, ok := strings.Cut(strings.TrimSpace(f[0]), "..")
		if !ok {
			hi = lo
		}
		for c := hex(lo); c <= hex(hi); c++ {
			set[c] = true
		}
	}
	return set
}

// aliasLines are NameAliases.txt's aliases, "XXXX name" each.
func aliasLines(path string) string {
	data, err := os.ReadFile(path)
	check(err)
	var b strings.Builder
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, ";")
		fmt.Fprintf(&b, "%s %s\n", f[0], f[1])
	}
	return b.String()
}

// seqLines are NamedSequences.txt's sequences, "name;XXXX XXXX" each.
func seqLines(path string) string {
	data, err := os.ReadFile(path)
	check(err)
	var b strings.Builder
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, ";")
		fmt.Fprintf(&b, "%s;%s\n", f[0], strings.TrimSpace(f[1]))
	}
	return b.String()
}

func uniq(dbs []dbRec, key func(dbRec) string) []string {
	m := map[string]bool{}
	for _, d := range dbs {
		m[key(d)] = true
	}
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func index(xs []string, s string) int {
	for i, x := range xs {
		if x == s {
			return i
		}
	}
	panic(s)
}

func hex(s string) int {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 16, 32)
	check(err)
	return int(v)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
