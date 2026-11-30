package unicodedb

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/samyfodil/warp/internal/mem"
)

// JavaScript's normalization data is x/text's (the data the Go body of String.prototype.normalize
// reads), laid out for machine code: JSNormTable is a header of five u32 words (the offsets, from the
// table's start, of the second index stage, the records, the decompositions and the composition pairs,
// then the pairs' count), the first index stage (one u16 block number for each NormBlock code points),
// the second stage (blocks of NormBlock u16 record numbers), the records, the decompositions (u32
// entries: a code point and its combining class shifted left by NormCCCShift) and the composition
// pairs. Hangul syllables are in none of them: they decompose and compose by arithmetic.

const (
	NormBlockShift = 6
	NormBlock      = 1 << NormBlockShift
	NormHeader     = 32
	NormCCCShift   = 24
	NormRecord     = 8
	NormPair       = 16
)

// A record is the decomposition canonical (NFD) of a code point and the one compatibility (NFKD)
// makes of it, each as an offset and a length in entries of the decompositions (length 0: none), and
// its combining class: u16 offset, u8 length, u8 length, u16 offset, u8 class, a pad byte.
const (
	NormRecCanonOff  = 0
	NormRecCanonLen  = 2
	NormRecCompatLen = 3
	NormRecCompatOff = 4
	NormRecCCC       = 6
)

// Hangul's arithmetic (UAX #15 §3.12).
const (
	NormSBase  = 0xAC00
	NormLBase  = 0x1100
	NormVBase  = 0x1161
	NormTBase  = 0x11A7
	NormLCount = 19
	NormVCount = 21
	NormTCount = 28
	NormNCount = NormVCount * NormTCount
	NormSCount = NormLCount * NormNCount
)

// jsNormGz is JSNormTable, made when x/text changes (TestJSNormTableUpToDate): made at run time it
// took a first normalize over half a second, where no interrupt reaches it.
//
//go:embed jsnorm.gz
var jsNormGz []byte

// JSNormTable is JavaScript's normalization table.
var JSNormTable = sync.OnceValues(func() ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(jsNormGz))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
})

// PinJSNormTable copies JSNormTable into a pinned cell of m, its body's address at mem.HdrJSNormTab
// (coreout.TableJSNorm).
func PinJSNormTable(m *mem.Memory) error {
	t, err := JSNormTable()
	if err != nil {
		return err
	}
	return pin(m, t, mem.HdrJSNormTab)
}

func isHangul(r rune) bool { return r >= NormSBase && r < NormSBase+NormSCount }

func buildJSNormTable() ([]byte, error) {
	type record struct {
		canonOff, compatOff uint16
		canonLen, compatLen uint8
		ccc                 uint8
	}
	var decomp []uint32
	offOf := map[string]uint16{}
	cccOf := func(r rune) uint8 {
		var b [utf8.UTFMax]byte
		return norm.NFC.Properties(b[:utf8.EncodeRune(b[:], r)]).CCC()
	}
	entries := func(s string) (uint16, uint8, error) {
		rs := []rune(s)
		if len(rs) > 255 {
			return 0, 0, fmt.Errorf("unicodedb: a decomposition of %d characters", len(rs))
		}
		key := string(rs)
		off, ok := offOf[key]
		if !ok {
			if len(decomp)+len(rs) > 1<<16 {
				return 0, 0, fmt.Errorf("unicodedb: JavaScript's normalization data has more than 65536 decomposition entries")
			}
			off = uint16(len(decomp))
			offOf[key] = off
			for _, c := range rs {
				decomp = append(decomp, uint32(c)|uint32(cccOf(c))<<NormCCCShift)
			}
		}
		return off, uint8(len(rs)), nil
	}
	records := []record{{}}
	recordOf := map[record]uint16{{}: 0}
	recs := make([]uint16, utf8.MaxRune+1)
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF || isHangul(r) {
			continue
		}
		s := string(r)
		var x record
		x.ccc = cccOf(r)
		var err error
		if d := norm.NFD.String(s); d != s {
			if x.canonOff, x.canonLen, err = entries(d); err != nil {
				return nil, err
			}
		}
		if d := norm.NFKD.String(s); d != s {
			if x.compatOff, x.compatLen, err = entries(d); err != nil {
				return nil, err
			}
		}
		i, ok := recordOf[x]
		if !ok {
			if len(records) == 1<<16 {
				return nil, fmt.Errorf("unicodedb: JavaScript's normalization data has more than 65535 records")
			}
			i = uint16(len(records))
			recordOf[x] = i
			records = append(records, x)
		}
		recs[r] = i
	}
	type pair struct{ a, b, c rune }
	var pairs []pair
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF || isHangul(r) {
			continue
		}
		d := []rune(norm.NFD.String(string(r)))
		if len(d) < 2 {
			continue
		}
		head := []rune(norm.NFC.String(string(d[:len(d)-1])))
		if len(head) == 1 && norm.NFC.String(string([]rune{head[0], d[len(d)-1]})) == string(r) {
			pairs = append(pairs, pair{head[0], d[len(d)-1], r})
		}
	}
	slices.SortFunc(pairs, func(x, y pair) int {
		if x.a != y.a {
			return int(x.a - y.a)
		}
		return int(x.b - y.b)
	})
	const n = utf8.MaxRune + 1
	const block = NormBlock
	stage1 := NormHeader
	var blocks [][]uint16
	blockOf := map[string]uint16{}
	index := make([]uint16, n/block)
	key := make([]byte, 2*block)
	for i := range n / block {
		for j, x := range recs[i*block : (i+1)*block] {
			binary.LittleEndian.PutUint16(key[2*j:], x)
		}
		k, ok := blockOf[string(key)]
		if !ok {
			if len(blocks) == 1<<16 {
				return nil, fmt.Errorf("unicodedb: JavaScript's normalization data has too many blocks")
			}
			k = uint16(len(blocks))
			blockOf[string(key)] = k
			blocks = append(blocks, recs[i*block:(i+1)*block])
		}
		index[i] = k
	}
	stage2 := stage1 + 2*len(index)
	recordsAt := stage2 + 2*block*len(blocks)
	decompAt := recordsAt + NormRecord*len(records)
	pairsAt := decompAt + 4*len(decomp)
	t := make([]byte, pairsAt+NormPair*len(pairs))
	for i, v := range []int{stage2, recordsAt, decompAt, pairsAt, len(pairs)} {
		binary.LittleEndian.PutUint32(t[4*i:], uint32(v))
	}
	for i, k := range index {
		binary.LittleEndian.PutUint16(t[stage1+2*i:], k)
	}
	for k, bl := range blocks {
		for j, x := range bl {
			binary.LittleEndian.PutUint16(t[stage2+2*block*k+2*j:], x)
		}
	}
	for i, x := range records {
		rec := t[recordsAt+NormRecord*i:]
		binary.LittleEndian.PutUint16(rec[NormRecCanonOff:], x.canonOff)
		rec[NormRecCanonLen] = x.canonLen
		rec[NormRecCompatLen] = x.compatLen
		binary.LittleEndian.PutUint16(rec[NormRecCompatOff:], x.compatOff)
		rec[NormRecCCC] = x.ccc
	}
	for i, e := range decomp {
		binary.LittleEndian.PutUint32(t[decompAt+4*i:], e)
	}
	for i, p := range pairs {
		binary.LittleEndian.PutUint64(t[pairsAt+NormPair*i:], uint64(p.a)<<32|uint64(p.b))
		binary.LittleEndian.PutUint32(t[pairsAt+NormPair*i+8:], uint32(p.c))
	}
	return t, nil
}
