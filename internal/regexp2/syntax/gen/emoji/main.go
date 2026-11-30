// Command emoji reads the Unicode emoji sequence data files and emits emoji_strings_tables.go:
// the ECMAScript "properties of strings" used by the RegExp `v` flag (Basic_Emoji,
// Emoji_Keycap_Sequence, RGI_Emoji_Flag_Sequence, RGI_Emoji_Modifier_Sequence,
// RGI_Emoji_Tag_Sequence, RGI_Emoji_ZWJ_Sequence; RGI_Emoji is their union, built at runtime).
//
// Data files (Unicode 17.0):
//   https://www.unicode.org/Public/17.0.0/emoji/emoji-sequences.txt
//   https://www.unicode.org/Public/17.0.0/emoji/emoji-zwj-sequences.txt
// Committed-output codegen (like Go's own unicode tables): the generated .go is checked in; rerun
// only to bump the Unicode version. Usage: go run ./gen/emoji -dir /path/to/emoji17 > emoji_strings_tables.go
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// the property names that have multi-code-point sequences, in a stable emit order.
var seqProps = []string{
	"Basic_Emoji",
	"Emoji_Keycap_Sequence",
	"RGI_Emoji_Flag_Sequence",
	"RGI_Emoji_Modifier_Sequence",
	"RGI_Emoji_Tag_Sequence",
	"RGI_Emoji_ZWJ_Sequence",
}

func parseCPs(field string) []rune {
	var rs []rune
	for _, tok := range strings.Fields(field) {
		v, err := strconv.ParseInt(tok, 16, 32)
		if err != nil {
			panic(err)
		}
		rs = append(rs, rune(v))
	}
	return rs
}

func main() {
	dir := flag.String("dir", "/tmp/emoji17", "directory with emoji-sequences.txt + emoji-zwj-sequences.txt")
	flag.Parse()

	seqs := map[string][]string{} // property -> list of multi-cp sequences (as Go strings)
	var basicRanges [][2]rune     // single-code-point members of Basic_Emoji (lo,hi)

	read := func(name string) {
		f, err := os.Open(*dir + "/" + name)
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
			parts := strings.Split(line, ";")
			if len(parts) < 2 {
				continue
			}
			cps := strings.TrimSpace(parts[0])
			typ := strings.TrimSpace(parts[1])
			if rng := strings.SplitN(cps, "..", 2); len(rng) == 2 {
				// a range of single code points (Basic_Emoji only)
				lo, _ := strconv.ParseInt(strings.TrimSpace(rng[0]), 16, 32)
				hi, _ := strconv.ParseInt(strings.TrimSpace(rng[1]), 16, 32)
				basicRanges = append(basicRanges, [2]rune{rune(lo), rune(hi)})
				continue
			}
			runes := parseCPs(cps)
			if len(runes) == 1 {
				basicRanges = append(basicRanges, [2]rune{runes[0], runes[0]})
				continue
			}
			seqs[typ] = append(seqs[typ], string(runes))
		}
		if err := sc.Err(); err != nil {
			panic(err)
		}
	}
	read("emoji-sequences.txt")
	read("emoji-zwj-sequences.txt")

	var b strings.Builder
	b.WriteString("// Code generated from Unicode 17.0 emoji-sequences.txt + emoji-zwj-sequences.txt. DO NOT EDIT.\n")
	b.WriteString("// Source: https://www.unicode.org/Public/17.0.0/emoji/ (see gen/emoji).\n\n")
	b.WriteString("package syntax\n\n")
	b.WriteString("// emojiStringSeqs maps each ECMAScript property of strings to its multi-code-point sequences.\n")
	b.WriteString("var emojiStringSeqs = map[string][]string{\n")
	for _, prop := range seqProps {
		list := seqs[prop]
		b.WriteString("\t" + strconv.Quote(prop) + ": {\n")
		for _, s := range list {
			b.WriteString("\t\t" + strconv.Quote(s) + ",\n")
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n\n")

	b.WriteString("// emojiBasicRanges holds the single-code-point members of Basic_Emoji.\n")
	b.WriteString("var emojiBasicRanges = []singleRange{\n")
	sort.Slice(basicRanges, func(i, j int) bool { return basicRanges[i][0] < basicRanges[j][0] })
	for _, r := range basicRanges {
		b.WriteString(fmt.Sprintf("\t{first: 0x%X, last: 0x%X},\n", r[0], r[1]))
	}
	b.WriteString("}\n")

	fmt.Print(b.String())
}
