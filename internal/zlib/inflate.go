// Package zlib is a port of zlib 1.3 (Jean-loup Gailly and Mark Adler): deflate and inflate with
// zlib's state, so a stream's bytes, its error messages and deflateCopy/inflateCopy are zlib's.
// Go's compress/flate makes valid streams but not zlib's bytes, and keeps no state a caller can
// copy.
package zlib

import (
	"hash/adler32"
	"hash/crc32"
)

// Return codes and flush values, as zlib.h numbers them.
const (
	OK           = 0
	StreamEnd    = 1
	NeedDict     = 2
	StreamError  = -2
	DataError    = -3
	MemError     = -4
	BufError     = -5
	VersionError = -6

	NoFlush      = 0
	PartialFlush = 1
	SyncFlush    = 2
	FullFlush    = 3
	Finish       = 4
	Block        = 5
	Trees        = 6
)

type code struct {
	op   uint8
	bits uint8
	val  uint16
}

const (
	enoughLens  = 852
	enoughDists = 592
	enough      = enoughLens + enoughDists
	maxBits     = 15
)

type codeType int

const (
	codesTable codeType = iota
	lensTable
	distsTable
)

var (
	lbase = [31]uint16{3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 15, 17, 19, 23, 27, 31, 35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258, 0, 0}
	lext  = [31]uint16{16, 16, 16, 16, 16, 16, 16, 16, 17, 17, 17, 17, 18, 18, 18, 18, 19, 19, 19, 19, 20, 20, 20, 20, 21, 21, 21, 21, 16, 198, 203}
	dbase = [32]uint16{1, 2, 3, 4, 5, 7, 9, 13, 17, 25, 33, 49, 65, 97, 129, 193, 257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097,
		6145, 8193, 12289, 16385, 24577, 0, 0}
	dext = [32]uint16{16, 16, 16, 16, 17, 17, 18, 18, 19, 19, 20, 20, 21, 21, 22, 22, 23, 23, 24, 24, 25, 25, 26, 26, 27, 27,
		28, 28, 29, 29, 64, 64}
)

// inflateTable is inftrees.c's inflate_table: it fills table from index *next with the decoding
// table for the lengths lens, returns 0, -1 for a bad set of lengths, 1 for too large a table.
func inflateTable(typ codeType, lens []uint16, table []code, next *int, bits *uint, work []uint16) int {
	codes := len(lens)
	var count, offs [maxBits + 1]uint16
	for sym := 0; sym < codes; sym++ {
		count[lens[sym]]++
	}
	root := *bits
	var max uint
	for max = maxBits; max >= 1; max-- {
		if count[max] != 0 {
			break
		}
	}
	if root > max {
		root = max
	}
	if max == 0 {
		here := code{op: 64, bits: 1}
		table[*next] = here
		table[*next+1] = here
		*next += 2
		*bits = 1
		return 0
	}
	var min uint
	for min = 1; min < max; min++ {
		if count[min] != 0 {
			break
		}
	}
	if root < min {
		root = min
	}
	left := 1
	for l := 1; l <= maxBits; l++ {
		left <<= 1
		left -= int(count[l])
		if left < 0 {
			return -1
		}
	}
	if left > 0 && (typ == codesTable || max != 1) {
		return -1
	}
	offs[1] = 0
	for l := 1; l < maxBits; l++ {
		offs[l+1] = offs[l] + count[l]
	}
	for sym := 0; sym < codes; sym++ {
		if lens[sym] != 0 {
			work[offs[lens[sym]]] = uint16(sym)
			offs[lens[sym]]++
		}
	}
	var base, extra []uint16
	var match uint
	switch typ {
	case codesTable:
		base, extra, match = work, work, 20
	case lensTable:
		base, extra, match = lbase[:], lext[:], 257
	default:
		base, extra, match = dbase[:], dext[:], 0
	}
	huff, sym, l := uint(0), 0, min
	start := *next
	nextIdx := start
	curr, drop := root, uint(0)
	low := ^uint(0)
	used := uint(1) << root
	mask := used - 1
	if (typ == lensTable && used > enoughLens) || (typ == distsTable && used > enoughDists) {
		return 1
	}
	for {
		var here code
		here.bits = uint8(l - drop)
		switch w := uint(work[sym]); {
		case w+1 < match:
			here.op, here.val = 0, uint16(w)
		case w >= match:
			here.op, here.val = uint8(extra[w-match]), base[w-match]
		default:
			here.op, here.val = 32+64, 0
		}
		incr := uint(1) << (l - drop)
		fill := uint(1) << curr
		min = fill
		for {
			fill -= incr
			table[nextIdx+int((huff>>drop)+fill)] = here
			if fill == 0 {
				break
			}
		}
		incr = 1 << (l - 1)
		for huff&incr != 0 {
			incr >>= 1
		}
		if incr != 0 {
			huff &= incr - 1
			huff += incr
		} else {
			huff = 0
		}
		sym++
		count[l]--
		if count[l] == 0 {
			if l == max {
				break
			}
			l = uint(lens[work[sym]])
		}
		if l > root && huff&mask != low {
			if drop == 0 {
				drop = root
			}
			nextIdx += int(min)
			curr = l - drop
			left := 1 << curr
			for curr+drop < max {
				left -= int(count[curr+drop])
				if left <= 0 {
					break
				}
				curr++
				left <<= 1
			}
			used += 1 << curr
			if (typ == lensTable && used > enoughLens) || (typ == distsTable && used > enoughDists) {
				return 1
			}
			low = huff & mask
			table[start+int(low)] = code{op: uint8(curr), bits: uint8(root), val: uint16(nextIdx - start)}
		}
	}
	if huff != 0 {
		table[nextIdx+int(huff)] = code{op: 64, bits: uint8(l - drop)}
	}
	*next = start + int(used)
	*bits = root
	return 0
}

type inflateMode int

const (
	modeHead inflateMode = iota + 16180
	modeFlags
	modeTime
	modeOS
	modeExLen
	modeExtra
	modeName
	modeComment
	modeHCRC
	modeDictID
	modeDict
	modeType
	modeTypeDo
	modeStored
	modeCopy_
	modeCopy
	modeTable
	modeLenLens
	modeCodeLens
	modeLen_
	modeLen
	modeLenExt
	modeDist
	modeDistExt
	modeMatch
	modeLit
	modeCheck
	modeLength
	modeDone
	modeBad
	modeMem
	modeSync
)

// Inflater is inflate's stream and state (z_stream and inflate_state). The state holds no pointers
// and lives in the caller's buffer with the window, so a stream is bytes the caller owns: copying
// them copies the stream, and the caller's memory accounting covers it.
type Inflater struct {
	*inflateState
	area   []byte
	window []byte
}

type inflateState struct {
	// The stream's counts, check value and message, as z_stream holds them.
	TotalIn, TotalOut uint64
	Adler             uint32
	msg               uint8

	mode         inflateMode
	last         bool
	wrap         int
	havedict     bool
	flags        int
	dmax         uint
	check        uint32
	total        uint64
	wbits        uint
	wsize, whave uint
	wnext        uint
	winCap       uint
	hold         uint64
	bits         uint
	length       uint
	offset       uint
	extra        uint
	lencode      int // index in codes, or -1 for the fixed tables
	distcode     int
	lenbits      uint
	distbits     uint
	fixed        bool
	ncode        uint
	nlen         uint
	ndist        uint
	have         uint
	next         int
	lens         [320]uint16
	work         [288]uint16
	codes        [enough]code
	sane         bool
	back         int
	was          uint
}

// The messages inflate leaves for a failed stream, by code.
const (
	msgNone = iota
	msgHeaderCRCMismatch
	msgIncorrectDataCheck
	msgIncorrectHeaderCheck
	msgIncorrectLengthCheck
	msgInvalidBitLengthRepeat
	msgInvalidBlockType
	msgInvalidCodeLengthsSet
	msgInvalidCodeMissingEndOfBlock
	msgInvalidDistanceCode
	msgInvalidDistanceTooFarBack
	msgInvalidDistancesSet
	msgInvalidLiteralLengthCode
	msgInvalidLiteralLengthsSet
	msgInvalidStoredBlockLengths
	msgInvalidWindowSize
	msgTooManyLengthOrDistanceSymbols
	msgUnknownCompressionMethod
	msgUnknownHeaderFlagsSet
)

var inflateMsgs = [...]string{"", "header crc mismatch", "incorrect data check", "incorrect header check", "incorrect length check", "invalid bit length repeat", "invalid block type", "invalid code lengths set", "invalid code -- missing end-of-block", "invalid distance code", "invalid distance too far back", "invalid distances set", "invalid literal/length code", "invalid literal/lengths set", "invalid stored block lengths", "invalid window size", "too many length or distance symbols", "unknown compression method", "unknown header flags set"}

// Msg is the stream's message (z_stream's msg), empty when it has none.
func (s *Inflater) Msg() string { return inflateMsgs[s.msg] }

var lenfix, distfix [512]code

func init() {
	var lens [320]uint16
	var work [288]uint16
	sym := 0
	for ; sym < 144; sym++ {
		lens[sym] = 8
	}
	for ; sym < 256; sym++ {
		lens[sym] = 9
	}
	for ; sym < 280; sym++ {
		lens[sym] = 7
	}
	for ; sym < 288; sym++ {
		lens[sym] = 8
	}
	next, bits := 0, uint(9)
	inflateTable(lensTable, lens[:288], lenfix[:], &next, &bits, work[:])
	for sym = 0; sym < 32; sym++ {
		lens[sym] = 5
	}
	next, bits = 0, 5
	inflateTable(distsTable, lens[:32], distfix[:], &next, &bits, work[:])
}

// inflateWBits checks inflateInit2's windowBits: 8..15 a zlib stream, -15..-8 raw deflate, 16
// more for gzip, 32 more to detect zlib or gzip, 0 (or 32) to take the size from the zlib header.
// It returns the wrap and the window's log size, or StreamError.
func inflateWBits(windowBits int) (wrap, wbits, ret int) {
	if windowBits < 0 {
		if windowBits < -15 {
			return 0, 0, StreamError
		}
		wrap = 0
		windowBits = -windowBits
	} else {
		wrap = (windowBits >> 4) + 5
		if windowBits < 48 {
			windowBits &= 15
		}
	}
	if windowBits != 0 && (windowBits < 8 || windowBits > 15) {
		return 0, 0, StreamError
	}
	return wrap, windowBits, OK
}

// InflaterSize is the size of the zeroed buffer NewInflater needs for windowBits, or StreamError.
func InflaterSize(windowBits int) (int, int) {
	_, wbits, ret := inflateWBits(windowBits)
	if ret != OK {
		return 0, ret
	}
	return stateSize[inflateState]() + inflateWindow(wbits), OK
}

func inflateWindow(wbits int) int {
	if wbits == 0 {
		wbits = MaxWBits
	}
	return 1 << wbits
}

// NewInflater is inflateInit2 in buf, a zeroed buffer of InflaterSize(windowBits) bytes; nil for a
// windowBits InflaterSize refuses.
func NewInflater(buf []byte, windowBits int) *Inflater {
	wrap, wbits, ret := inflateWBits(windowBits)
	if ret != OK {
		return nil
	}
	s := &Inflater{}
	s.inflateState, s.area = stateAt[inflateState](buf)
	s.winCap = uint(inflateWindow(wbits))
	s.window = s.area[:s.winCap]
	s.wrap = wrap
	s.wbits = uint(wbits)
	s.Reset()
	return s
}

// BindInflater is the stream NewInflater made in buf, at buf's current address.
func BindInflater(buf []byte) *Inflater {
	st, area := stateAt[inflateState](buf)
	return &Inflater{inflateState: st, area: area, window: area[:st.winCap]}
}

// CopyTo is inflateCopy into buf, a buffer of the size this stream's was made with.
func (s *Inflater) CopyTo(buf []byte) *Inflater {
	st, area := stateAt[inflateState](buf)
	*st = *s.inflateState
	copy(area, s.area)
	return BindInflater(buf)
}

// Reset is inflateReset.
func (s *Inflater) Reset() int {
	s.wsize, s.whave, s.wnext = 0, 0, 0
	s.total, s.TotalIn, s.TotalOut = 0, 0, 0
	s.msg = msgNone
	if s.wrap != 0 {
		s.Adler = uint32(s.wrap & 1)
	}
	s.mode = modeHead
	s.last = false
	s.havedict = false
	s.flags = -1
	s.dmax = 32768
	s.hold, s.bits = 0, 0
	s.lencode, s.distcode, s.next = 0, 0, 0
	s.fixed = false
	s.sane = true
	s.back = -1
	return OK
}

// SetDictionary is inflateSetDictionary.
func (s *Inflater) SetDictionary(dict []byte) int {
	if s.wrap != 0 && s.mode != modeDict {
		return StreamError
	}
	if s.mode == modeDict {
		if adler32.Checksum(dict) != s.check {
			return DataError
		}
	}
	s.updateWindow(dict, uint(len(dict)))
	s.havedict = true
	return OK
}

// NeedsDictionary reports whether inflate stopped for a preset dictionary (Z_NEED_DICT).
func (s *Inflater) NeedsDictionary() bool { return s.mode == modeDict }

func (s *Inflater) updateWindow(end []byte, copyN uint) {
	if s.wsize == 0 {
		s.wsize = 1 << s.wbits
		s.wnext, s.whave = 0, 0
	}
	e := uint(len(end))
	if copyN >= s.wsize {
		copy(s.window, end[e-s.wsize:e])
		s.wnext = 0
		s.whave = s.wsize
		return
	}
	dist := s.wsize - s.wnext
	if dist > copyN {
		dist = copyN
	}
	copy(s.window[s.wnext:], end[e-copyN:e-copyN+dist])
	copyN -= dist
	if copyN != 0 {
		copy(s.window, end[e-copyN:e])
		s.wnext = copyN
		s.whave = s.wsize
	} else {
		s.wnext += dist
		if s.wnext == s.wsize {
			s.wnext = 0
		}
		if s.whave < s.wsize {
			s.whave += dist
		}
	}
}

func (s *Inflater) lenTable() []code {
	if s.fixed {
		return lenfix[:]
	}
	return s.codes[s.lencode:]
}

func (s *Inflater) distTable() []code {
	if s.fixed {
		return distfix[:]
	}
	return s.codes[s.distcode:]
}

var order = [19]uint16{16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15}

func crcAdd(check uint32, b ...byte) uint32 { return crc32.Update(check, crc32.IEEETable, b) }

// Inflate is inflate(): it decompresses from in into out, and returns how much of each it used and
// zlib's return code.
func (s *Inflater) Inflate(in, out []byte, flush int) (nin, nout int, ret int) {
	if s.mode == modeType {
		s.mode = modeTypeDo
	}
	next, put := 0, 0
	have, left := uint(len(in)), uint(len(out))
	hold, bits := s.hold, s.bits
	inStart, outStart := have, left
	ret = OK

	pull := func() bool {
		if have == 0 {
			return false
		}
		have--
		hold += uint64(in[next]) << bits
		next++
		bits += 8
		return true
	}
	need := func(n uint) bool {
		for bits < n {
			if !pull() {
				return false
			}
		}
		return true
	}
	bitsOf := func(n uint) uint { return uint(hold) & (1<<n - 1) }
	drop := func(n uint) {
		hold >>= n
		bits -= n
	}
	initBits := func() { hold, bits = 0, 0 }

loop:
	for {
		switch s.mode {
		case modeHead:
			if s.wrap == 0 {
				s.mode = modeTypeDo
				break
			}
			if !need(16) {
				break loop
			}
			if s.wrap&2 != 0 && hold == 0x8b1f {
				if s.wbits == 0 {
					s.wbits = 15
				}
				s.check = crcAdd(0, byte(hold), byte(hold>>8))
				initBits()
				s.mode = modeFlags
				break
			}
			if s.wrap&1 == 0 || (bitsOf(8)<<8+uint(hold>>8))%31 != 0 {
				s.msg = msgIncorrectHeaderCheck
				s.mode = modeBad
				break
			}
			if bitsOf(4) != 8 {
				s.msg = msgUnknownCompressionMethod
				s.mode = modeBad
				break
			}
			drop(4)
			l := bitsOf(4) + 8
			if s.wbits == 0 {
				s.wbits = l
			}
			if l > 15 || l > s.wbits {
				s.msg = msgInvalidWindowSize
				s.mode = modeBad
				break
			}
			s.dmax = 1 << l
			s.flags = 0
			s.check = 1
			s.Adler = 1
			if hold&0x200 != 0 {
				s.mode = modeDictID
			} else {
				s.mode = modeType
			}
			initBits()
		case modeFlags:
			if !need(16) {
				break loop
			}
			s.flags = int(hold)
			if s.flags&0xff != 8 {
				s.msg = msgUnknownCompressionMethod
				s.mode = modeBad
				break
			}
			if s.flags&0xe000 != 0 {
				s.msg = msgUnknownHeaderFlagsSet
				s.mode = modeBad
				break
			}
			if s.flags&0x0200 != 0 && s.wrap&4 != 0 {
				s.check = crcAdd(s.check, byte(hold), byte(hold>>8))
			}
			initBits()
			s.mode = modeTime
			fallthrough
		case modeTime:
			if !need(32) {
				break loop
			}
			if s.flags&0x0200 != 0 && s.wrap&4 != 0 {
				s.check = crcAdd(s.check, byte(hold), byte(hold>>8), byte(hold>>16), byte(hold>>24))
			}
			initBits()
			s.mode = modeOS
			fallthrough
		case modeOS:
			if !need(16) {
				break loop
			}
			if s.flags&0x0200 != 0 && s.wrap&4 != 0 {
				s.check = crcAdd(s.check, byte(hold), byte(hold>>8))
			}
			initBits()
			s.mode = modeExLen
			fallthrough
		case modeExLen:
			if s.flags&0x0400 != 0 {
				if !need(16) {
					break loop
				}
				s.length = uint(hold & 0xffff)
				if s.flags&0x0200 != 0 && s.wrap&4 != 0 {
					s.check = crcAdd(s.check, byte(hold), byte(hold>>8))
				}
				initBits()
			}
			s.mode = modeExtra
			fallthrough
		case modeExtra:
			if s.flags&0x0400 != 0 {
				c := s.length
				if c > have {
					c = have
				}
				if c != 0 {
					if s.flags&0x0200 != 0 && s.wrap&4 != 0 {
						s.check = crc32.Update(s.check, crc32.IEEETable, in[next:next+int(c)])
					}
					have -= c
					next += int(c)
					s.length -= c
				}
				if s.length != 0 {
					break loop
				}
			}
			s.length = 0
			s.mode = modeName
			fallthrough
		case modeName:
			if s.flags&0x0800 != 0 {
				if have == 0 {
					break loop
				}
				c := uint(0)
				var l byte
				for {
					l = in[next+int(c)]
					c++
					if l == 0 || c >= have {
						break
					}
				}
				if s.flags&0x0200 != 0 && s.wrap&4 != 0 {
					s.check = crc32.Update(s.check, crc32.IEEETable, in[next:next+int(c)])
				}
				have -= c
				next += int(c)
				if l != 0 {
					break loop
				}
			}
			s.length = 0
			s.mode = modeComment
			fallthrough
		case modeComment:
			if s.flags&0x1000 != 0 {
				if have == 0 {
					break loop
				}
				c := uint(0)
				var l byte
				for {
					l = in[next+int(c)]
					c++
					if l == 0 || c >= have {
						break
					}
				}
				if s.flags&0x0200 != 0 && s.wrap&4 != 0 {
					s.check = crc32.Update(s.check, crc32.IEEETable, in[next:next+int(c)])
				}
				have -= c
				next += int(c)
				if l != 0 {
					break loop
				}
			}
			s.mode = modeHCRC
			fallthrough
		case modeHCRC:
			if s.flags&0x0200 != 0 {
				if !need(16) {
					break loop
				}
				if s.wrap&4 != 0 && uint32(hold) != s.check&0xffff {
					s.msg = msgHeaderCRCMismatch
					s.mode = modeBad
					break
				}
				initBits()
			}
			s.check = 0
			s.Adler = 0
			s.mode = modeType
		case modeDictID:
			if !need(32) {
				break loop
			}
			h := uint32(hold)
			s.check = h>>24 | h>>8&0xff00 | h<<8&0xff0000 | h<<24
			s.Adler = s.check
			initBits()
			s.mode = modeDict
			fallthrough
		case modeDict:
			if !s.havedict {
				s.hold, s.bits = hold, bits
				return int(inStart - have), int(outStart - left), NeedDict
			}
			s.check = 1
			s.Adler = 1
			s.mode = modeType
			fallthrough
		case modeType:
			if flush == Block || flush == Trees {
				break loop
			}
			fallthrough
		case modeTypeDo:
			if s.last {
				hold >>= bits & 7
				bits -= bits & 7
				s.mode = modeCheck
				break
			}
			if !need(3) {
				break loop
			}
			s.last = bitsOf(1) == 1
			drop(1)
			switch bitsOf(2) {
			case 0:
				s.mode = modeStored
			case 1:
				s.fixed = true
				s.lenbits, s.distbits = 9, 5
				s.mode = modeLen_
				if flush == Trees {
					drop(2)
					break loop
				}
			case 2:
				s.mode = modeTable
			case 3:
				s.msg = msgInvalidBlockType
				s.mode = modeBad
			}
			drop(2)
		case modeStored:
			hold >>= bits & 7
			bits -= bits & 7
			if !need(32) {
				break loop
			}
			if hold&0xffff != (hold>>16)^0xffff {
				s.msg = msgInvalidStoredBlockLengths
				s.mode = modeBad
				break
			}
			s.length = uint(hold & 0xffff)
			initBits()
			s.mode = modeCopy_
			if flush == Trees {
				break loop
			}
			fallthrough
		case modeCopy_:
			s.mode = modeCopy
			fallthrough
		case modeCopy:
			c := s.length
			if c != 0 {
				if c > have {
					c = have
				}
				if c > left {
					c = left
				}
				if c == 0 {
					break loop
				}
				copy(out[put:], in[next:next+int(c)])
				have -= c
				next += int(c)
				left -= c
				put += int(c)
				s.length -= c
				break
			}
			s.mode = modeType
		case modeTable:
			if !need(14) {
				break loop
			}
			s.nlen = bitsOf(5) + 257
			drop(5)
			s.ndist = bitsOf(5) + 1
			drop(5)
			s.ncode = bitsOf(4) + 4
			drop(4)
			if s.nlen > 286 || s.ndist > 30 {
				s.msg = msgTooManyLengthOrDistanceSymbols
				s.mode = modeBad
				break
			}
			s.have = 0
			s.mode = modeLenLens
			fallthrough
		case modeLenLens:
			for s.have < s.ncode {
				if !need(3) {
					break loop
				}
				s.lens[order[s.have]] = uint16(bitsOf(3))
				s.have++
				drop(3)
			}
			for s.have < 19 {
				s.lens[order[s.have]] = 0
				s.have++
			}
			s.fixed = false
			s.next = 0
			s.lencode = 0
			s.lenbits = 7
			if inflateTable(codesTable, s.lens[:19], s.codes[:], &s.next, &s.lenbits, s.work[:]) != 0 {
				s.msg = msgInvalidCodeLengthsSet
				s.mode = modeBad
				break
			}
			s.have = 0
			s.mode = modeCodeLens
			fallthrough
		case modeCodeLens:
			for s.have < s.nlen+s.ndist {
				var here code
				for {
					here = s.codes[s.lencode+int(bitsOf(s.lenbits))]
					if uint(here.bits) <= bits {
						break
					}
					if !pull() {
						break loop
					}
				}
				if here.val < 16 {
					drop(uint(here.bits))
					s.lens[s.have] = here.val
					s.have++
					continue
				}
				var l uint16
				var c uint
				switch here.val {
				case 16:
					if !need(uint(here.bits) + 2) {
						break loop
					}
					drop(uint(here.bits))
					if s.have == 0 {
						s.msg = msgInvalidBitLengthRepeat
						s.mode = modeBad
						break
					}
					l = s.lens[s.have-1]
					c = 3 + bitsOf(2)
					drop(2)
				case 17:
					if !need(uint(here.bits) + 3) {
						break loop
					}
					drop(uint(here.bits))
					c = 3 + bitsOf(3)
					drop(3)
				default:
					if !need(uint(here.bits) + 7) {
						break loop
					}
					drop(uint(here.bits))
					c = 11 + bitsOf(7)
					drop(7)
				}
				if s.mode == modeBad {
					break
				}
				if s.have+c > s.nlen+s.ndist {
					s.msg = msgInvalidBitLengthRepeat
					s.mode = modeBad
					break
				}
				for ; c > 0; c-- {
					s.lens[s.have] = l
					s.have++
				}
			}
			if s.mode == modeBad {
				break
			}
			if s.lens[256] == 0 {
				s.msg = msgInvalidCodeMissingEndOfBlock
				s.mode = modeBad
				break
			}
			s.next = 0
			s.lencode = 0
			s.lenbits = 9
			if inflateTable(lensTable, s.lens[:s.nlen], s.codes[:], &s.next, &s.lenbits, s.work[:]) != 0 {
				s.msg = msgInvalidLiteralLengthsSet
				s.mode = modeBad
				break
			}
			s.distcode = s.next
			s.distbits = 6
			if inflateTable(distsTable, s.lens[s.nlen:s.nlen+s.ndist], s.codes[:], &s.next, &s.distbits, s.work[:]) != 0 {
				s.msg = msgInvalidDistancesSet
				s.mode = modeBad
				break
			}
			s.mode = modeLen_
			if flush == Trees {
				break loop
			}
			fallthrough
		case modeLen_:
			s.mode = modeLen
			fallthrough
		case modeLen:
			if have >= 6 && left >= 258 {
				next, put, hold, bits = s.inflateFast(in, out, next, put, hold, bits)
				have, left = uint(len(in)-next), uint(len(out)-put)
				if s.mode == modeType {
					s.back = -1
				}
				break
			}
			s.back = 0
			lt := s.lenTable()
			var here code
			for {
				here = lt[bitsOf(s.lenbits)]
				if uint(here.bits) <= bits {
					break
				}
				if !pull() {
					break loop
				}
			}
			if here.op != 0 && here.op&0xf0 == 0 {
				last := here
				for {
					here = lt[uint(last.val)+(bitsOf(uint(last.bits)+uint(last.op))>>last.bits)]
					if uint(last.bits)+uint(here.bits) <= bits {
						break
					}
					if !pull() {
						break loop
					}
				}
				drop(uint(last.bits))
				s.back += int(last.bits)
			}
			drop(uint(here.bits))
			s.back += int(here.bits)
			s.length = uint(here.val)
			if here.op == 0 {
				s.mode = modeLit
				break
			}
			if here.op&32 != 0 {
				s.back = -1
				s.mode = modeType
				break
			}
			if here.op&64 != 0 {
				s.msg = msgInvalidLiteralLengthCode
				s.mode = modeBad
				break
			}
			s.extra = uint(here.op) & 15
			s.mode = modeLenExt
			fallthrough
		case modeLenExt:
			if s.extra != 0 {
				if !need(s.extra) {
					break loop
				}
				s.length += bitsOf(s.extra)
				drop(s.extra)
				s.back += int(s.extra)
			}
			s.was = s.length
			s.mode = modeDist
			fallthrough
		case modeDist:
			dt := s.distTable()
			var here code
			for {
				here = dt[bitsOf(s.distbits)]
				if uint(here.bits) <= bits {
					break
				}
				if !pull() {
					break loop
				}
			}
			if here.op&0xf0 == 0 {
				last := here
				for {
					here = dt[uint(last.val)+(bitsOf(uint(last.bits)+uint(last.op))>>last.bits)]
					if uint(last.bits)+uint(here.bits) <= bits {
						break
					}
					if !pull() {
						break loop
					}
				}
				drop(uint(last.bits))
				s.back += int(last.bits)
			}
			drop(uint(here.bits))
			s.back += int(here.bits)
			if here.op&64 != 0 {
				s.msg = msgInvalidDistanceCode
				s.mode = modeBad
				break
			}
			s.offset = uint(here.val)
			s.extra = uint(here.op) & 15
			s.mode = modeDistExt
			fallthrough
		case modeDistExt:
			if s.extra != 0 {
				if !need(s.extra) {
					break loop
				}
				s.offset += bitsOf(s.extra)
				drop(s.extra)
				s.back += int(s.extra)
			}
			s.mode = modeMatch
			fallthrough
		case modeMatch:
			if left == 0 {
				break loop
			}
			c := outStart - left
			var from []byte
			var fromIdx int
			if s.offset > c {
				c = s.offset - c
				if c > s.whave {
					if s.sane {
						s.msg = msgInvalidDistanceTooFarBack
						s.mode = modeBad
						break
					}
				}
				if c > s.wnext {
					c -= s.wnext
					from, fromIdx = s.window, int(s.wsize-c)
				} else {
					from, fromIdx = s.window, int(s.wnext-c)
				}
				if c > s.length {
					c = s.length
				}
			} else {
				from, fromIdx = out, put-int(s.offset)
				c = s.length
			}
			if c > left {
				c = left
			}
			left -= c
			s.length -= c
			for ; c > 0; c-- {
				out[put] = from[fromIdx]
				put++
				fromIdx++
			}
			if s.length == 0 {
				s.mode = modeLen
			}
		case modeLit:
			if left == 0 {
				break loop
			}
			out[put] = byte(s.length)
			put++
			left--
			s.mode = modeLen
		case modeCheck:
			if s.wrap != 0 {
				if !need(32) {
					break loop
				}
				o := outStart - left
				s.TotalOut += uint64(o)
				s.total += uint64(o)
				if s.wrap&4 != 0 && o != 0 {
					s.check = s.updateCheck(s.check, out[put-int(o):put])
					s.Adler = s.check
				}
				outStart = left
				want := uint32(hold)
				if s.flags == 0 {
					want = want>>24 | want>>8&0xff00 | want<<8&0xff0000 | want<<24
				}
				if s.wrap&4 != 0 && want != s.check {
					s.msg = msgIncorrectDataCheck
					s.mode = modeBad
					break
				}
				initBits()
			}
			s.mode = modeLength
			fallthrough
		case modeLength:
			if s.wrap != 0 && s.flags != 0 {
				if !need(32) {
					break loop
				}
				if s.wrap&4 != 0 && uint32(hold) != uint32(s.total) {
					s.msg = msgIncorrectLengthCheck
					s.mode = modeBad
					break
				}
				initBits()
			}
			s.mode = modeDone
			fallthrough
		case modeDone:
			ret = StreamEnd
			break loop
		case modeBad:
			ret = DataError
			break loop
		case modeMem:
			return 0, 0, MemError
		default:
			return 0, 0, StreamError
		}
	}
	// inf_leave
	s.hold, s.bits = hold, bits
	produced := outStart - left
	if s.wsize != 0 || (produced != 0 && s.mode < modeBad && (s.mode < modeCheck || flush != Finish)) {
		s.updateWindow(out[:put], produced)
	}
	usedIn := inStart - have
	s.TotalIn += uint64(usedIn)
	s.TotalOut += uint64(produced)
	s.total += uint64(produced)
	if s.wrap&4 != 0 && produced != 0 {
		s.check = s.updateCheck(s.check, out[put-int(produced):put])
		s.Adler = s.check
	}
	if ((usedIn == 0 && produced == 0) || flush == Finish) && ret == OK {
		ret = BufError
	}
	return int(inStart - have), put, ret
}

// inflateFast is inffast.c's inflate_fast: it decodes while at least 6 input bytes and 258 output
// bytes remain, reading input as zlib's does, and gives back the whole bytes it read ahead.
func (s *Inflater) inflateFast(in, out []byte, next, put int, hold uint64, bits uint) (int, int, uint64, uint) {
	last, end := len(in)-5, len(out)-257
	lcode, dcode := s.lenTable(), s.distTable()
	lmask, dmask := uint64(1)<<s.lenbits-1, uint64(1)<<s.distbits-1
	window, wsize, whave, wnext := s.window, s.wsize, s.whave, s.wnext
	for {
		if bits < 15 {
			hold |= uint64(in[next])<<bits | uint64(in[next+1])<<(bits+8)
			next += 2
			bits += 16
		}
		here := lcode[hold&lmask]
		for {
			hold >>= here.bits
			bits -= uint(here.bits)
			if op := here.op; op == 0 || op&(16|64) != 0 {
				break
			}
			here = lcode[uint(here.val)+uint(hold)&(1<<here.op-1)]
		}
		switch op := uint(here.op); {
		case op == 0:
			out[put] = byte(here.val)
			put++
		case op&16 != 0:
			length := int(here.val)
			if op &= 15; op != 0 {
				if bits < op {
					hold |= uint64(in[next]) << bits
					next++
					bits += 8
				}
				length += int(uint(hold) & (1<<op - 1))
				hold >>= op
				bits -= op
			}
			if bits < 15 {
				hold |= uint64(in[next])<<bits | uint64(in[next+1])<<(bits+8)
				next += 2
				bits += 16
			}
			here = dcode[hold&dmask]
			for {
				hold >>= here.bits
				bits -= uint(here.bits)
				if here.op&(16|64) != 0 {
					break
				}
				here = dcode[uint(here.val)+uint(hold)&(1<<here.op-1)]
			}
			if here.op&16 == 0 {
				s.msg = msgInvalidDistanceCode
				s.mode = modeBad
				goto done
			}
			dist := int(here.val)
			if op = uint(here.op) & 15; bits < op {
				hold |= uint64(in[next]) << bits
				next++
				bits += 8
				if bits < op {
					hold |= uint64(in[next]) << bits
					next++
					bits += 8
				}
			}
			dist += int(uint(hold) & (1<<op - 1))
			hold >>= op
			bits -= op
			if dist > put {
				back := uint(dist - put)
				if back > whave {
					s.msg = msgInvalidDistanceTooFarBack
					s.mode = modeBad
					goto done
				}
				if back > wnext {
					// The copy starts in the window's older part, before wnext.
					n := put + copy(out[put:put+min(length, int(back-wnext))], window[wsize+wnext-back:wsize])
					length -= n - put
					put, back = n, wnext
				}
				n := copy(out[put:put+min(length, int(back))], window[wnext-back:wnext])
				put += n
				length -= n
			}
			put = copyBack(out, put, dist, length)
		case op&32 != 0:
			s.mode = modeType
			goto done
		default:
			s.msg = msgInvalidLiteralLengthCode
			s.mode = modeBad
			goto done
		}
		if next >= last || put >= end {
			break
		}
	}
done:
	n := bits >> 3
	next -= int(n)
	bits -= n << 3
	hold &= 1<<bits - 1
	return next, put, hold, bits
}

// copyBack writes n bytes at out[put:], each the byte dist before it, as an LZ77 match copies.
func copyBack(out []byte, put, dist, n int) int {
	src := put - dist
	for n > 0 {
		k := copy(out[put:put+n], out[src:put])
		put += k
		n -= k
	}
	return put
}

func (s *Inflater) updateCheck(check uint32, b []byte) uint32 {
	if s.flags != 0 {
		return crc32.Update(check, crc32.IEEETable, b)
	}
	return adler32Update(check, b)
}

// adler32Update continues an Adler-32 from check over b.
func adler32Update(check uint32, b []byte) uint32 {
	const mod = 65521
	s1, s2 := check&0xffff, check>>16
	for len(b) > 0 {
		n := min(len(b), 5552)
		for _, c := range b[:n] {
			s1 += uint32(c)
			s2 += s1
		}
		s1 %= mod
		s2 %= mod
		b = b[n:]
	}
	return s2<<16 | s1
}
