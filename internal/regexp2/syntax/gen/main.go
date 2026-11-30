// Command gen reads the Unicode 17.0.0 UCD files and emits unicode17_tables.go: the RangeTables for
// every ECMAScript-supported \p{...} property escape (General_Category, Script, Script_Extensions, and
// the binary properties), keyed by every valid form/alias. Run from the repo root:
//
//	B=https://www.unicode.org/Public/17.0.0/ucd
//	mkdir -p /tmp/ucd17/extracted /tmp/ucd17/emoji
//	for f in Scripts.txt ScriptExtensions.txt PropList.txt DerivedCoreProperties.txt \
//	         DerivedNormalizationProps.txt PropertyAliases.txt PropertyValueAliases.txt; do
//	  curl -sSo /tmp/ucd17/$f $B/$f
//	done
//	curl -sSo /tmp/ucd17/extracted/DerivedGeneralCategory.txt   $B/extracted/DerivedGeneralCategory.txt
//	curl -sSo /tmp/ucd17/extracted/DerivedBinaryProperties.txt  $B/extracted/DerivedBinaryProperties.txt
//	curl -sSo /tmp/ucd17/emoji/emoji-data.txt                   $B/emoji/emoji-data.txt
//	go run ./internal/regexp2/syntax/gen -ucd /tmp/ucd17 -o internal/regexp2/syntax/unicode17_tables.go
//
// The UCD files come from https://www.unicode.org/Public/17.0.0/ucd/ . This is committed-output codegen
// (like Go's own unicode tables) — the data file is checked in; rerun only to bump the Unicode version.
// The output is deterministic: every table-emission loop iterates a sorted key list, so rerunning on the
// same inputs produces a byte-identical file.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type rng struct{ lo, hi rune }

// parseUCD reads a semicolon UCD file and calls fn(lo, hi, fields) for each data line. fields are the
// `;`-separated columns after the code-point column, trimmed, with the trailing ` # comment` removed.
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
			lo = hexRune(cp[:dd])
			hi = hexRune(cp[dd+2:])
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

// parseFields reads a semicolon file whose first column is NOT a code point (the alias files) and calls
// fn with the trimmed, comment-stripped columns.
func parseFields(path string, fn func(f []string)) {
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
		if strings.TrimSpace(line) == "" {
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
	n, err := strconv.ParseInt(strings.TrimSpace(s), 16, 32)
	if err != nil {
		panic(fmt.Sprintf("bad hex %q: %v", s, err))
	}
	return rune(n)
}

// coalesce sorts ranges and merges adjacent/overlapping ones.
func coalesce(rs []rng) []rng {
	if len(rs) == 0 {
		return rs
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].lo < rs[j].lo })
	out := rs[:1]
	for _, r := range rs[1:] {
		last := &out[len(out)-1]
		if r.lo <= last.hi+1 {
			if r.hi > last.hi {
				last.hi = r.hi
			}
		} else {
			out = append(out, r)
		}
	}
	return out
}

func union(sets ...[]rng) []rng {
	var all []rng
	for _, s := range sets {
		all = append(all, s...)
	}
	return coalesce(all)
}

// subtract returns the code points in a that are not in b.
func subtract(a, b []rng) []rng {
	return complement(union(complement(coalesce(a)), b))
}

// sortedKeys returns the map's keys in ascending order, so every table-emission loop is
// iteration-order independent (Go randomizes map ranging; without this the u17tN numbering —
// and therefore the whole output file — differs run to run).
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// complement returns the code points in [0,10FFFF] not covered by rs.
func complement(rs []rng) []rng {
	rs = coalesce(rs)
	var out []rng
	next := rune(0)
	for _, r := range rs {
		if r.lo > next {
			out = append(out, rng{next, r.lo - 1})
		}
		if r.hi+1 > next {
			next = r.hi + 1
		}
	}
	if next <= 0x10FFFF {
		out = append(out, rng{next, 0x10FFFF})
	}
	return out
}

// The ECMAScript-supported binary properties (canonical long names), per the spec table of binary
// Unicode property aliases. ASCII/Any/Assigned are computed; the rest come from the UCD files.
var ecmaBinary = []string{
	"ASCII_Hex_Digit", "Alphabetic", "Bidi_Control", "Bidi_Mirrored", "Case_Ignorable", "Cased",
	"Changes_When_Casefolded", "Changes_When_Casemapped", "Changes_When_Lowercased",
	"Changes_When_NFKC_Casefolded", "Changes_When_Titlecased", "Changes_When_Uppercased",
	"Dash", "Default_Ignorable_Code_Point", "Deprecated", "Diacritic", "Emoji", "Emoji_Component",
	"Emoji_Modifier", "Emoji_Modifier_Base", "Emoji_Presentation", "Extended_Pictographic", "Extender",
	"Grapheme_Base", "Grapheme_Extend", "Hex_Digit", "IDS_Binary_Operator", "IDS_Trinary_Operator",
	"ID_Continue", "ID_Start", "Ideographic", "Join_Control", "Logical_Order_Exception", "Lowercase",
	"Math", "Noncharacter_Code_Point", "Pattern_Syntax", "Pattern_White_Space", "Quotation_Mark",
	"Radical", "Regional_Indicator", "Sentence_Terminal", "Soft_Dotted", "Terminal_Punctuation",
	"Unified_Ideograph", "Uppercase", "Variation_Selector", "White_Space", "XID_Continue", "XID_Start",
}

// gcCompounds: ECMAScript-supported compound General_Category values and their component abbreviations.
var gcCompounds = map[string][]string{
	"L":  {"Lu", "Ll", "Lt", "Lm", "Lo"},
	"LC": {"Lu", "Ll", "Lt"},
	"M":  {"Mn", "Mc", "Me"},
	"N":  {"Nd", "Nl", "No"},
	"P":  {"Pc", "Pd", "Ps", "Pe", "Pi", "Pf", "Po"},
	"S":  {"Sm", "Sc", "Sk", "So"},
	"Z":  {"Zs", "Zl", "Zp"},
	"C":  {"Cc", "Cf", "Cs", "Co", "Cn"},
}

func main() {
	ucd := flag.String("ucd", "/tmp/ucd17", "directory with Unicode 17 UCD files")
	out := flag.String("o", "internal/regexp2/syntax/unicode17_tables.go", "output Go file")
	flag.Parse()
	p := func(name string) string { return filepath.Join(*ucd, name) }

	// General_Category (specific values, e.g. Lu, Cn) from the derived file.
	gc := map[string][]rng{}
	parseUCD(p("extracted/DerivedGeneralCategory.txt"), func(lo, hi rune, f []string) {
		gc[f[0]] = append(gc[f[0]], rng{lo, hi})
	})
	for k := range gc {
		gc[k] = coalesce(gc[k])
	}
	for name, parts := range gcCompounds {
		var sets [][]rng
		for _, pt := range parts {
			sets = append(sets, gc[pt])
		}
		gc[name] = union(sets...)
	}

	// Scripts (long names, e.g. Latin) + Script_Extensions (short codes per code point).
	scripts := map[string][]rng{}
	parseUCD(p("Scripts.txt"), func(lo, hi rune, f []string) {
		scripts[f[0]] = append(scripts[f[0]], rng{lo, hi})
	})
	for k := range scripts {
		scripts[k] = coalesce(scripts[k])
	}
	// Scripts.txt carries `@missing: 0000..10FFFF; Unknown`, i.e. Unknown (Zzzz) is the DEFAULT value
	// and is never listed as a data row. It is a real ECMAScript-reachable value (\p{Script=Unknown}),
	// so derive it as the complement of every listed script.
	{
		var listed [][]rng
		for _, k := range sortedKeys(scripts) {
			listed = append(listed, scripts[k])
		}
		scripts["Unknown"] = complement(union(listed...))
	}
	scxByShort := map[string][]rng{}
	var scxListed []rng // every code point with an EXPLICIT Script_Extensions entry
	parseUCD(p("ScriptExtensions.txt"), func(lo, hi rune, f []string) {
		scxListed = append(scxListed, rng{lo, hi})
		for _, short := range strings.Fields(f[0]) {
			scxByShort[short] = append(scxByShort[short], rng{lo, hi})
		}
	})
	scxListed = coalesce(scxListed)

	// Binary properties: union across PropList / DerivedCoreProperties / DerivedBinaryProperties /
	// DerivedNormalizationProps / emoji.
	bin := map[string][]rng{}
	collectBin := func(path string) {
		parseUCD(path, func(lo, hi rune, f []string) {
			bin[f[0]] = append(bin[f[0]], rng{lo, hi}) // only single-value (binary) rows matter; enumerated rows (e.g. InCB; Linker) are ignored by allowlist below
		})
	}
	collectBin(p("PropList.txt"))
	collectBin(p("DerivedCoreProperties.txt"))
	collectBin(p("extracted/DerivedBinaryProperties.txt")) // Bidi_Mirrored
	collectBin(p("DerivedNormalizationProps.txt"))         // Changes_When_NFKC_Casefolded
	collectBin(p("emoji/emoji-data.txt"))
	for k := range bin {
		bin[k] = coalesce(bin[k])
	}
	bin["ASCII"] = []rng{{0, 0x7F}}
	bin["Any"] = []rng{{0, 0x10FFFF}}
	bin["Assigned"] = complement(gc["Cn"])

	// Property-value aliases (PropertyValueAliases.txt): `gc ; Lu ; Uppercase_Letter [; …]`, `sc ; Latn ; Latin`.
	gcAliases := map[string][]string{}  // canonical abbr -> all names (incl. abbr + long + extra)
	scAliases := map[string][]string{}  // canonical (long) -> all names (short + long)
	scShortToLong := map[string]string{} // script short code -> long name
	parseFields(p("PropertyValueAliases.txt"), func(f []string) {
		if len(f) < 3 {
			return
		}
		switch f[0] {
		case "gc":
			abbr, names := f[1], dedup(f[1:])
			gcAliases[abbr] = names
		case "sc":
			short, long := f[1], f[2]
			scShortToLong[short] = long
			scAliases[long] = dedup(f[1:])
		}
	})
	// gc compounds carry their own aliases (P↔Punctuation, etc.); PropertyValueAliases lists them too.

	// Binary-property name aliases (PropertyAliases.txt): `Alpha ; Alphabetic`, `WSpace ; White_Space ; space`.
	binAliases := map[string][]string{} // canonical long -> all names
	for _, b := range ecmaBinary {
		binAliases[b] = []string{b}
	}
	bidiM := map[string]bool{"ASCII": true, "Any": true, "Assigned": true}
	for _, b := range ecmaBinary {
		bidiM[b] = true
	}
	parseFields(p("PropertyAliases.txt"), func(f []string) {
		if len(f) < 2 {
			return
		}
		// Find which (if any) field is an ecmaBinary canonical name; alias all fields to it.
		for _, name := range f {
			if _, ok := binAliases[name]; ok {
				binAliases[name] = dedup(append(binAliases[name], f...))
				break
			}
		}
	})

	// ── assemble: distinct tables + the key→table map ──
	g := &gen{tabIndex: map[string]int{}}
	add := func(keys []string, rs []rng) {
		idx := g.table(rs)
		for _, k := range keys {
			g.keys = append(g.keys, kv{k, idx})
		}
	}
	// General_Category: lone form + gc=/General_Category= for every alias.
	for _, abbr := range sortedKeys(gc) {
		rs := gc[abbr]
		names := gcAliases[abbr]
		if names == nil {
			names = []string{abbr}
		}
		var keys []string
		for _, n := range names {
			keys = append(keys, n, "gc="+n, "General_Category="+n)
		}
		add(keys, rs)
	}
	// Binary properties: lone form only, all aliases.
	for _, b := range ecmaBinary {
		add(binAliases[b], bin[b])
	}
	for _, b := range []string{"ASCII", "Any", "Assigned"} {
		add([]string{b}, bin[b])
	}
	// Scripts: sc=/Script= for short+long. (Bare \p{Latin} is NOT ES-valid, so no lone key.)
	for _, long := range sortedKeys(scripts) {
		rs := scripts[long]
		names := scAliases[long]
		if names == nil {
			names = []string{long}
		}
		var keys []string
		for _, n := range names {
			keys = append(keys, "sc="+n, "Script="+n)
		}
		add(keys, rs)
	}
	scLongToShort := map[string]string{}
	for _, s := range sortedKeys(scShortToLong) {
		scLongToShort[scShortToLong[s]] = s
	}
	// Script_Extensions (UAX #24): an EXPLICIT ScriptExtensions.txt entry REPLACES the code point's
	// Script value — "All code points not explicitly listed for Script_Extensions have as their value
	// the corresponding Script property value." So scx=X is the code points with sc=X and no explicit
	// entry, PLUS every explicitly-listed code point whose set contains X. Unioning the whole Script
	// range set instead (the obvious-looking shortcut) wrongly keeps e.g. U+00B7 — sc=Common, explicit
	// scx={Avst Cari …} — inside scx=Common, and likewise over-fills scx=Inherited.
	for _, long := range sortedKeys(scripts) {
		base := scripts[long]
		rs := union(subtract(base, scxListed), scxByShort[scLongToShort[long]])
		names := scAliases[long]
		if names == nil {
			names = []string{long}
		}
		var keys []string
		for _, n := range names {
			keys = append(keys, "scx="+n, "Script_Extensions="+n)
		}
		add(keys, rs)
	}

	g.write(*out)
	fmt.Printf("wrote %s: %d tables, %d keys\n", *out, len(g.tables), len(g.keys))
}

func dedup(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

type kv struct {
	key string
	idx int
}

type gen struct {
	tables   [][]rng
	tabIndex map[string]int
	keys     []kv
}

// table interns a range set (dedups identical tables across aliases/scripts) and returns its index.
func (g *gen) table(rs []rng) int {
	rs = coalesce(rs)
	var sb strings.Builder
	for _, r := range rs {
		fmt.Fprintf(&sb, "%x-%x,", r.lo, r.hi)
	}
	sig := sb.String()
	if i, ok := g.tabIndex[sig]; ok {
		return i
	}
	i := len(g.tables)
	g.tables = append(g.tables, rs)
	g.tabIndex[sig] = i
	return i
}

func (g *gen) write(path string) {
	var b strings.Builder
	b.WriteString("// Code generated by gen from Unicode 17.0.0 UCD. DO NOT EDIT.\n\n")
	b.WriteString("package syntax\n\nimport \"unicode\"\n\n")
	for i, rs := range g.tables {
		fmt.Fprintf(&b, "var u17t%d = &unicode.RangeTable{", i)
		var r16, r32 []rng
		for _, r := range rs {
			if r.hi <= 0xFFFF {
				r16 = append(r16, r)
			} else if r.lo > 0xFFFF {
				r32 = append(r32, r)
			} else {
				r16 = append(r16, rng{r.lo, 0xFFFF})
				r32 = append(r32, rng{0x10000, r.hi})
			}
		}
		if len(r16) > 0 {
			b.WriteString("R16:[]unicode.Range16{")
			for _, r := range r16 {
				fmt.Fprintf(&b, "{0x%x,0x%x,1},", r.lo, r.hi)
			}
			b.WriteString("}")
		}
		if len(r32) > 0 {
			if len(r16) > 0 {
				b.WriteString(",")
			}
			b.WriteString("R32:[]unicode.Range32{")
			for _, r := range r32 {
				fmt.Fprintf(&b, "{0x%x,0x%x,1},", r.lo, r.hi)
			}
			b.WriteString("}")
		}
		b.WriteString("}\n")
	}
	b.WriteString("\n// unicode17 maps every ECMAScript \\p{...} property-escape form to its Unicode 17 RangeTable.\n")
	b.WriteString("var unicode17 = map[string]*unicode.RangeTable{\n")
	sort.Slice(g.keys, func(i, j int) bool { return g.keys[i].key < g.keys[j].key })
	for _, k := range g.keys {
		fmt.Fprintf(&b, "\t%q: u17t%d,\n", k.key, k.idx)
	}
	b.WriteString("}\n")
	// gofmt the output here rather than leaving it to a manual post-step, so the checked-in file is
	// exactly what this command writes and `go run … && git diff --exit-code` is a valid staleness check.
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, src, 0o644); err != nil {
		panic(err)
	}
}
