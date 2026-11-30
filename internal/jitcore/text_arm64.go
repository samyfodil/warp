package jitcore

import "unsafe"

func handTextEnd()

func textRange() (p *byte, n uintptr)

// Text is the kernels' code, from the first to past the last: every kernel and everything they
// jump to.
func Text() []byte {
	p, n := textRange()
	return unsafe.Slice(p, n)
}

// SelfContained reports whether every PC-relative reference in code (B, BL, B.cond, CBZ, CBNZ,
// TBZ, TBNZ, ADR, LDR literal; ADRP to a page code overlaps) reaches inside it, so that a copy at
// the same offset in a 4 KiB page refers to nothing but itself. The kernels hold no literal pools:
// every word is an instruction.
func SelfContained(code []byte) bool {
	lo := uintptr(unsafe.Pointer(unsafe.SliceData(code)))
	hi := lo + uintptr(len(code))
	sx := func(v uint32, bits uint) int64 { return int64(int32(v<<(32-bits)) >> (32 - bits)) }
	for i := 0; i+4 <= len(code); i += 4 {
		w := uint32(code[i]) | uint32(code[i+1])<<8 | uint32(code[i+2])<<16 | uint32(code[i+3])<<24
		pc := int64(lo) + int64(i)
		var at int64
		page := false
		switch {
		case w&0x7C000000 == 0x14000000: // B, BL
			at = pc + sx(w&0x3FFFFFF, 26)*4
		case w&0xFF000010 == 0x54000000, w&0x7E000000 == 0x34000000, w&0x3B000000 == 0x18000000: // B.cond, CBZ/CBNZ, LDR literal
			at = pc + sx(w>>5&0x7FFFF, 19)*4
		case w&0x7E000000 == 0x36000000: // TBZ, TBNZ
			at = pc + sx(w>>5&0x3FFF, 14)*4
		case w&0x9F000000 == 0x10000000: // ADR
			at = pc + sx(w>>5&0x7FFFF<<2|w>>29&3, 21)
		case w&0x9F000000 == 0x90000000: // ADRP
			at, page = pc&^0xFFF+sx(w>>5&0x7FFFF<<2|w>>29&3, 21)*4096, true
		default:
			continue
		}
		if page && at >= int64(lo&^0xFFF) && at < int64(hi) {
			continue
		}
		if at < int64(lo) || at >= int64(hi) {
			return false
		}
	}
	return true
}
