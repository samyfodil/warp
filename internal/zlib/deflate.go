package zlib

import (
	"encoding/binary"
	"hash/crc32"
	"math/bits"
	"runtime"
	"unsafe"
)

// deflate.c: the compressor's state, the matchers for each level and strategy, and deflate().

// Compression levels and strategies, as zlib.h numbers them.
const (
	NoCompression      = 0
	BestSpeed          = 1
	BestCompression    = 9
	DefaultCompression = -1

	Filtered        = 1
	HuffmanOnly     = 2
	RLE             = 3
	Fixed           = 4
	DefaultStrategy = 0

	Deflated    = 8
	MaxWBits    = 15
	MaxMemLevel = 9
	DefMemLevel = 8
)

const (
	minMatch     = 3
	maxMatch     = 258
	minLookahead = maxMatch + minMatch + 1
	winInit      = maxMatch
	tooFar       = 4096
	maxStored    = 65535
	presetDict   = 0x20

	initState   = 42
	gzipState   = 57
	busyState   = 113
	finishState = 666
)

type blockState int

const (
	needMore blockState = iota
	blockDone
	finishStarted
	finishDone
)

type config struct {
	goodLength, maxLazy, niceLength, maxChain uint
	fn                                        int
}

const (
	fnStored = iota
	fnFast
	fnSlow
)

var configurationTable = [10]config{
	{0, 0, 0, 0, fnStored},
	{4, 4, 8, 4, fnFast},
	{4, 5, 16, 8, fnFast},
	{4, 6, 32, 32, fnFast},
	{4, 4, 16, 16, fnSlow},
	{8, 16, 32, 32, fnSlow},
	{8, 16, 128, 128, fnSlow},
	{8, 32, 128, 256, fnSlow},
	{32, 128, 258, 1024, fnSlow},
	{32, 258, 258, 4096, fnSlow},
}

// osCode is the gzip header's OS byte zlib writes on this host.
var osCode = map[string]byte{"darwin": 19, "windows": 10}[runtime.GOOS]

func init() {
	if osCode == 0 {
		osCode = 3
	}
}

// Deflater is deflate's stream and state (z_stream and deflate_state). As Inflater's, the state
// holds no pointers and lives in the caller's buffer with the window, hash chains and pending
// output.
type Deflater struct {
	*deflateState
	area       []byte
	window     []byte
	prev, head []uint16
	pendingBuf []byte
	symBuf     []byte

	in     []byte // the input deflate is reading (next_in, avail_in)
	inPos  int
	out    []byte // the output it is writing (next_out, avail_out)
	outPos int
}

type deflateState struct {
	TotalIn, TotalOut uint64
	Adler             uint32
	msg               uint8

	status         int
	pendingBufSize int
	pendingOut     int
	pending        int
	wrap           int
	lastFlush      int

	wSize, wBits, wMask uint
	windowSize          uint64
	insH                uint
	hashSize, hashBits  uint
	hashMask, hashShift uint
	blockStart          int64
	matchLength         uint
	prevMatch           uint
	matchAvailable      bool
	strstart            uint
	matchStart          uint
	lookahead           uint
	prevLength          uint
	maxChainLength      uint
	maxLazyMatch        uint
	level               int
	strategy            int
	goodMatch           uint
	niceMatch           uint

	dynLtree [heapSize]ctData
	dynDtree [2*dCodes + 1]ctData
	blTree   [2*blCodes + 1]ctData
	lDesc    treeDesc
	dDesc    treeDesc
	blDesc   treeDesc
	blCount  [maxBits + 1]uint16
	heap     [2*lCodes + 1]int
	heapLen  int
	heapMax  int
	key      [heapSize]uint32

	litBufsize uint
	symNext    int
	symEnd     int
	optLen     uint64
	staticLen  uint64
	matches    uint
	insert     uint
	biBuf      uint16
	biValid    int
	highWater  uint64
	// chromium is Chromium's zlib (node's): strings hash by their first four bytes, in at least 15
	// bits.
	chromium bool
}

type deflateParams struct {
	level, wrap, wBits, memLevel, strategy int
	chromium                               bool
}

// windowPadding is the slack Chromium's zlib leaves after the window: its hash reads four bytes.
const windowPadding = 8

func (p deflateParams) hashBits() int {
	if p.chromium && p.memLevel+7 < 15 {
		return 15
	}
	return p.memLevel + 7
}

// checkDeflate checks deflateInit2's arguments: level 0..9 or -1, method Deflated, windowBits
// 8..15 for zlib, -15..-8 raw, 16 more for gzip, memLevel 1..9, a strategy.
func checkDeflate(level, method, windowBits, memLevel, strategy int) (deflateParams, int) {
	wrap := 1
	if level == DefaultCompression {
		level = 6
	}
	if windowBits < 0 {
		wrap = 0
		if windowBits < -15 {
			return deflateParams{}, StreamError
		}
		windowBits = -windowBits
	} else if windowBits > 15 {
		wrap = 2
		windowBits -= 16
	}
	if memLevel < 1 || memLevel > MaxMemLevel || method != Deflated || windowBits < 8 || windowBits > 15 ||
		level < 0 || level > 9 || strategy < 0 || strategy > Fixed || (windowBits == 8 && wrap != 1) {
		return deflateParams{}, StreamError
	}
	if windowBits == 8 {
		windowBits = 9
	}
	return deflateParams{level: level, wrap: wrap, wBits: windowBits, memLevel: memLevel, strategy: strategy}, OK
}

func (p deflateParams) areaSize() int {
	wSize := 1 << p.wBits
	pad := 0
	if p.chromium {
		pad = 2 * windowPadding
	}
	return 2*wSize + pad + 2*wSize + 2*(1<<p.hashBits()) + 4*(1<<(p.memLevel+6))
}

// DeflaterSize is the size of the zeroed buffer NewDeflater needs for these arguments, or
// StreamError.
func DeflaterSize(level, method, windowBits, memLevel, strategy int) (int, int) {
	return deflaterSize(level, method, windowBits, memLevel, strategy, false)
}

// ChromiumDeflaterSize is DeflaterSize for NewChromiumDeflater.
func ChromiumDeflaterSize(level, method, windowBits, memLevel, strategy int) (int, int) {
	return deflaterSize(level, method, windowBits, memLevel, strategy, true)
}

func deflaterSize(level, method, windowBits, memLevel, strategy int, chromium bool) (int, int) {
	p, ret := checkDeflate(level, method, windowBits, memLevel, strategy)
	if ret != OK {
		return 0, ret
	}
	p.chromium = chromium
	return stateSize[deflateState]() + p.areaSize(), OK
}

// NewDeflater is deflateInit2 in buf, a buffer of DeflaterSize bytes, which need not be zeroed;
// nil for arguments DeflaterSize refuses.
func NewDeflater(buf []byte, level, method, windowBits, memLevel, strategy int) *Deflater {
	return newDeflater(buf, level, method, windowBits, memLevel, strategy, false)
}

// NewChromiumDeflater is deflateInit2 as Chromium's zlib, which node bundles, does it: the same
// format, but strings are hashed by their first four bytes into at least 15 bits, so the matches,
// and the bytes, are node's. buf is a buffer of ChromiumDeflaterSize bytes, which need not be zeroed.
func NewChromiumDeflater(buf []byte, level, method, windowBits, memLevel, strategy int) *Deflater {
	return newDeflater(buf, level, method, windowBits, memLevel, strategy, true)
}

// newDeflater zeroes what Chromium's deflateInit2 zeroes, the window and prev, besides the state;
// the reset clears the hash heads, and the pending buffer is written before it is read.
func newDeflater(buf []byte, level, method, windowBits, memLevel, strategy int, chromium bool) *Deflater {
	p, ret := checkDeflate(level, method, windowBits, memLevel, strategy)
	if ret != OK {
		return nil
	}
	p.chromium = chromium
	st, _ := stateAt[deflateState](buf)
	*st = deflateState{}
	st.chromium = chromium
	st.wrap = p.wrap
	st.wBits = uint(p.wBits)
	st.wSize = 1 << st.wBits
	st.wMask = st.wSize - 1
	st.hashBits = uint(p.hashBits())
	st.hashSize = 1 << st.hashBits
	st.hashMask = st.hashSize - 1
	st.hashShift = (st.hashBits + minMatch - 1) / minMatch
	st.litBufsize = 1 << (p.memLevel + 6)
	st.pendingBufSize = int(st.litBufsize) * 4
	st.symEnd = int(st.litBufsize-1) * 3
	st.level = p.level
	st.strategy = p.strategy
	s := BindDeflater(buf)
	clear(s.window)
	clear(s.prev)
	s.Reset()
	return s
}

// BindDeflater is the stream NewDeflater made in buf, at buf's current address. sym_buf overlays
// pending_buf after its first lit_bufsize bytes, as in zlib 1.3.
func BindDeflater(buf []byte) *Deflater {
	st, area := stateAt[deflateState](buf)
	s := &Deflater{deflateState: st, area: area}
	w := 2 * int(st.wSize)
	pad := 0
	if st.chromium {
		pad = 2 * windowPadding
	}
	s.window, area = area[:w+pad], area[w+pad:]
	s.prev, area = u16s(area[:w]), area[w:]
	s.head, area = u16s(area[:2*st.hashSize]), area[2*st.hashSize:]
	s.pendingBuf = area[:st.pendingBufSize]
	s.symBuf = s.pendingBuf[st.litBufsize:]
	return s
}

// CopyTo is deflateCopy into buf, a buffer of the size this stream's was made with.
func (s *Deflater) CopyTo(buf []byte) *Deflater {
	st, area := stateAt[deflateState](buf)
	*st = *s.deflateState
	copy(area, s.area)
	return BindDeflater(buf)
}

// Reset is deflateReset.
func (s *Deflater) Reset() {
	s.TotalIn, s.TotalOut = 0, 0
	s.msg = 0
	s.pending = 0
	s.pendingOut = 0
	if s.wrap < 0 {
		s.wrap = -s.wrap
	}
	if s.wrap == 2 {
		s.status = gzipState
		s.Adler = 0
	} else {
		s.status = initState
		s.Adler = 1
	}
	s.lastFlush = -2
	s.trInit()
	s.lmInit()
}

// Params is deflateParams: a new level and strategy from here on. A change of compression function
// or strategy first flushes what is buffered as a block, which needs in to be empty and the block
// taken (out has room); Params answers BufError when it is not.
func (s *Deflater) Params(level, strategy int) int {
	if level == DefaultCompression {
		level = 6
	}
	if level < 0 || level > 9 || strategy < 0 || strategy > Fixed {
		return StreamError
	}
	if (strategy != s.strategy || configurationTable[s.level].fn != configurationTable[level].fn) && s.lastFlush != -2 {
		if _, _, ret := s.Deflate(nil, nil, Block); ret == StreamError {
			return ret
		}
		if uint64(int64(s.strstart)-s.blockStart)+uint64(s.lookahead) != 0 {
			return BufError
		}
	}
	if s.level != level {
		if s.level == 0 && s.matches != 0 {
			if s.matches == 1 {
				s.slideHash()
			} else {
				s.clearHash()
			}
			s.matches = 0
		}
		s.level = level
		c := configurationTable[level]
		s.maxLazyMatch = c.maxLazy
		s.goodMatch = c.goodLength
		s.niceMatch = c.niceLength
		s.maxChainLength = c.maxChain
	}
	s.strategy = strategy
	return OK
}

func (s *Deflater) clearHash() {
	for i := range s.head {
		s.head[i] = 0
	}
}

func (s *Deflater) lmInit() {
	s.windowSize = 2 * uint64(s.wSize)
	s.clearHash()
	c := configurationTable[s.level]
	s.maxLazyMatch = c.maxLazy
	s.goodMatch = c.goodLength
	s.niceMatch = c.niceLength
	s.maxChainLength = c.maxChain
	s.strstart = 0
	s.blockStart = 0
	s.lookahead = 0
	s.insert = 0
	s.matchLength, s.prevLength = minMatch-1, minMatch-1
	s.matchAvailable = false
	s.insH = 0
}

func (s *Deflater) maxDist() uint { return s.wSize - minLookahead }

func (s *Deflater) updateHash(h uint, c byte) uint {
	return ((h << s.hashShift) ^ uint(c)) & s.hashMask
}

// insertString is INSERT_STRING, or Chromium's insert_string: it returns the previous head of
// str's hash chain.
func (s *Deflater) insertString(str uint) uint {
	if s.chromium {
		return s.insertChromium(str)
	}
	return s.insertZlib(str)
}

// insertChromium and insertZlib are insertString of each hash, each small enough for Go to inline
// into the match loops, which pick one per string.
func (s *Deflater) insertChromium(str uint) uint {
	s.insH = uint((binary.LittleEndian.Uint32(s.window[str:])*66521+66521)>>16) & s.hashMask
	return s.chain(str)
}

func (s *Deflater) insertZlib(str uint) uint {
	s.insH = s.updateHash(s.insH, s.window[str+minMatch-1])
	return s.chain(str)
}

// insertRun inserts the strings at str+1 to str+n that start at or before maxInsert, the strings
// inside a match the match loops add to the hash chains.
func (s *Deflater) insertRun(str, n, maxInsert uint) {
	last := min(str+n, maxInsert)
	if last <= str {
		return
	}
	win, head, prev, hashMask, wMask := s.window, s.head, s.prev, s.hashMask, s.wMask
	h := s.insH
	if s.chromium {
		_ = win[last+3]
		p := unsafe.Pointer(unsafe.SliceData(win))
		for i := str + 1; i <= last; i++ {
			h = uint((binary.LittleEndian.Uint32((*[4]byte)(unsafe.Add(p, i))[:])*66521+66521)>>16) & hashMask
			prev[i&wMask] = head[h]
			head[h] = uint16(i)
		}
	} else {
		shift := s.hashShift
		for i := str + 1; i <= last; i++ {
			h = ((h << shift) ^ uint(win[i+minMatch-1])) & hashMask
			prev[i&wMask] = head[h]
			head[h] = uint16(i)
		}
	}
	s.insH = h
}

// chain links str at the head of hash chain insH, returning the head it displaced.
func (s *Deflater) chain(str uint) uint {
	head := s.head[s.insH]
	s.prev[str&s.wMask] = head
	s.head[s.insH] = uint16(str)
	return uint(head)
}

// SetDictionary is deflateSetDictionary.
func (s *Deflater) SetDictionary(dict []byte) int {
	wrap := s.wrap
	if wrap == 2 || (wrap == 1 && s.status != initState) || s.lookahead != 0 {
		return StreamError
	}
	if wrap == 1 {
		s.Adler = adler32Update(s.Adler, dict)
	}
	s.wrap = 0
	if uint(len(dict)) >= s.wSize {
		if wrap == 0 {
			s.clearHash()
			s.strstart = 0
			s.blockStart = 0
			s.insert = 0
		}
		dict = dict[uint(len(dict))-s.wSize:]
	}
	in, inPos := s.in, s.inPos
	s.in, s.inPos = dict, 0
	s.fillWindow()
	for s.lookahead >= minMatch {
		str := s.strstart
		n := s.lookahead - (minMatch - 1)
		for {
			s.insertString(str)
			str++
			n--
			if n == 0 {
				break
			}
		}
		s.strstart = str
		s.lookahead = minMatch - 1
		s.fillWindow()
	}
	s.strstart += s.lookahead
	s.blockStart = int64(s.strstart)
	s.insert = s.lookahead
	s.lookahead = 0
	s.matchLength, s.prevLength = minMatch-1, minMatch-1
	s.matchAvailable = false
	s.in, s.inPos = in, inPos
	s.wrap = wrap
	return OK
}

func (s *Deflater) availIn() uint  { return uint(len(s.in) - s.inPos) }
func (s *Deflater) availOut() uint { return uint(len(s.out) - s.outPos) }

func (s *Deflater) flushPending() {
	s.trFlushBits()
	l := s.pending
	if uint(l) > s.availOut() {
		l = int(s.availOut())
	}
	if l == 0 {
		return
	}
	copy(s.out[s.outPos:], s.pendingBuf[s.pendingOut:s.pendingOut+l])
	s.outPos += l
	s.pendingOut += l
	s.TotalOut += uint64(l)
	s.pending -= l
	if s.pending == 0 {
		s.pendingOut = 0
	}
}

// readBuf is read_buf: up to size input bytes into buf, updating the check value.
func (s *Deflater) readBuf(buf []byte, size uint) uint {
	l := s.availIn()
	if l > size {
		l = size
	}
	if l == 0 {
		return 0
	}
	copy(buf, s.in[s.inPos:s.inPos+int(l)])
	if s.wrap == 1 {
		s.Adler = adler32Update(s.Adler, buf[:l])
	} else if s.wrap == 2 {
		s.Adler = crc32.Update(s.Adler, crc32.IEEETable, buf[:l])
	}
	s.inPos += int(l)
	s.TotalIn += uint64(l)
	return l
}

func (s *Deflater) slideHash() {
	wsize := s.wSize
	for i := range s.head {
		m := uint(s.head[i])
		if m >= wsize {
			s.head[i] = uint16(m - wsize)
		} else {
			s.head[i] = 0
		}
	}
	for i := range s.prev {
		m := uint(s.prev[i])
		if m >= wsize {
			s.prev[i] = uint16(m - wsize)
		} else {
			s.prev[i] = 0
		}
	}
}

func (s *Deflater) fillWindow() {
	wsize := s.wSize
	for {
		more := uint(s.windowSize - uint64(s.lookahead) - uint64(s.strstart))
		if s.strstart >= wsize+s.maxDist() {
			copy(s.window, s.window[wsize:2*wsize-more])
			s.matchStart -= wsize
			s.strstart -= wsize
			s.blockStart -= int64(wsize)
			if s.insert > s.strstart {
				s.insert = s.strstart
			}
			s.slideHash()
			more += wsize
		}
		if s.availIn() == 0 {
			break
		}
		n := s.readBuf(s.window[s.strstart+s.lookahead:], more)
		s.lookahead += n
		if s.chromium { // its hash reads four bytes
			if s.lookahead+s.insert > minMatch {
				str := s.strstart - s.insert
				for s.insert != 0 {
					s.insertString(str)
					str++
					s.insert--
					if s.lookahead+s.insert <= minMatch {
						break
					}
				}
			}
		} else if s.lookahead+s.insert >= minMatch {
			str := s.strstart - s.insert
			s.insH = uint(s.window[str])
			s.insH = s.updateHash(s.insH, s.window[str+1])
			for s.insert != 0 {
				s.insH = s.updateHash(s.insH, s.window[str+minMatch-1])
				s.prev[str&s.wMask] = s.head[s.insH]
				s.head[s.insH] = uint16(str)
				str++
				s.insert--
				if s.lookahead+s.insert < minMatch {
					break
				}
			}
		}
		if !(s.lookahead < minLookahead && s.availIn() != 0) {
			break
		}
	}
	if s.highWater < s.windowSize {
		curr := uint64(s.strstart) + uint64(s.lookahead)
		if s.highWater < curr {
			init := s.windowSize - curr
			if init > winInit {
				init = winInit
			}
			clear(s.window[curr : curr+init])
			s.highWater = curr + init
		} else if s.highWater < curr+winInit {
			init := curr + winInit - s.highWater
			if init > s.windowSize-s.highWater {
				init = s.windowSize - s.highWater
			}
			clear(s.window[s.highWater : s.highWater+init])
			s.highWater += init
		}
	}
}

func (s *Deflater) longestMatch(curMatch uint) uint {
	chainLength := s.maxChainLength
	scan := s.strstart
	bestLen := uint(s.prevLength)
	niceMatch := s.niceMatch
	limit := uint(0)
	if s.strstart > s.maxDist() {
		limit = s.strstart - s.maxDist()
	}
	if s.prevLength >= s.goodMatch {
		chainLength >>= 2
	}
	niceMatch = min(niceMatch, s.lookahead)
	win, prev, wMask, matchStart := s.window, s.prev, s.wMask, s.matchStart
	_ = win[scan+maxMatch]
	p := unsafe.Pointer(unsafe.SliceData(win))
	scanStart := at16(p, scan)
	scanEnd := at16(p, scan+bestLen-1)
	for {
		match := curMatch
		_ = win[match+maxMatch]
		if at16(p, match+bestLen-1) == scanEnd && at16(p, match) == scanStart {
			// Bytes 3 to 258 are compared, the bytes zlib's loop compares: it never compares byte 2.
			l := uint(maxMatch)
			for k := uint(3); k < maxMatch; k += 8 {
				if x := at64(p, scan+k) ^ at64(p, match+k); x != 0 {
					l = min(k+uint(bits.TrailingZeros64(x))>>3, maxMatch)
					break
				}
			}
			if l > bestLen {
				matchStart = curMatch
				bestLen = l
				if l >= niceMatch {
					break
				}
				scanEnd = at16(p, scan+bestLen-1)
			}
		}
		curMatch = uint(prev[curMatch&wMask])
		if curMatch <= limit {
			break
		}
		chainLength--
		if chainLength == 0 {
			break
		}
	}
	s.matchStart = matchStart
	return min(bestLen, s.lookahead)
}

// at16 and at64 load the little-endian value at p+i; the caller has bounds-checked i.
func at16(p unsafe.Pointer, i uint) uint16 {
	return binary.LittleEndian.Uint16((*[2]byte)(unsafe.Add(p, i))[:])
}

func at64(p unsafe.Pointer, i uint) uint64 {
	return binary.LittleEndian.Uint64((*[8]byte)(unsafe.Add(p, i))[:])
}

// flushBlockOnly is FLUSH_BLOCK_ONLY.
func (s *Deflater) flushBlockOnly(last int) {
	var buf []byte
	if s.blockStart >= 0 {
		buf = s.window[s.blockStart:]
	}
	s.trFlushBlock(buf, int(int64(s.strstart)-s.blockStart), last)
	s.blockStart = int64(s.strstart)
	s.flushPending()
}

func (s *Deflater) deflateStored(flush int) blockState {
	minBlock := min(uint(s.pendingBufSize-5), s.wSize)
	var l, left, have, last uint
	used := s.availIn()
	for {
		l = maxStored
		have = uint(s.biValid+42) >> 3
		if s.availOut() < have {
			break
		}
		have = s.availOut() - have
		left = uint(int64(s.strstart) - s.blockStart)
		if uint64(l) > uint64(left)+uint64(s.availIn()) {
			l = left + s.availIn()
		}
		if l > have {
			l = have
		}
		if l < minBlock && ((l == 0 && flush != Finish) || flush == NoFlush || l != left+s.availIn()) {
			break
		}
		last = 0
		if flush == Finish && l == left+s.availIn() {
			last = 1
		}
		s.trStoredBlock(nil, 0, int(last))
		s.pendingBuf[s.pending-4] = byte(l)
		s.pendingBuf[s.pending-3] = byte(l >> 8)
		s.pendingBuf[s.pending-2] = ^byte(l)
		s.pendingBuf[s.pending-1] = ^byte(l >> 8)
		s.flushPending()
		if left != 0 {
			if left > l {
				left = l
			}
			copy(s.out[s.outPos:], s.window[s.blockStart:s.blockStart+int64(left)])
			s.outPos += int(left)
			s.TotalOut += uint64(left)
			s.blockStart += int64(left)
			l -= left
		}
		if l != 0 {
			s.readBuf(s.out[s.outPos:], l)
			s.outPos += int(l)
			s.TotalOut += uint64(l)
		}
		if last != 0 {
			break
		}
	}
	used -= s.availIn()
	if used != 0 {
		if used >= s.wSize {
			s.matches = 2
			copy(s.window, s.in[s.inPos-int(s.wSize):s.inPos])
			s.strstart = s.wSize
			s.insert = s.strstart
		} else {
			if s.windowSize-uint64(s.strstart) <= uint64(used) {
				s.strstart -= s.wSize
				copy(s.window, s.window[s.wSize:s.wSize+s.strstart])
				if s.matches < 2 {
					s.matches++
				}
				if s.insert > s.strstart {
					s.insert = s.strstart
				}
			}
			copy(s.window[s.strstart:], s.in[s.inPos-int(used):s.inPos])
			s.strstart += used
			s.insert += min(used, s.wSize-s.insert)
		}
		s.blockStart = int64(s.strstart)
	}
	if s.highWater < uint64(s.strstart) {
		s.highWater = uint64(s.strstart)
	}
	if last != 0 {
		return finishDone
	}
	if flush != NoFlush && flush != Finish && s.availIn() == 0 && int64(s.strstart) == s.blockStart {
		return blockDone
	}
	have = uint(s.windowSize - uint64(s.strstart))
	if s.availIn() > have && s.blockStart >= int64(s.wSize) {
		s.blockStart -= int64(s.wSize)
		s.strstart -= s.wSize
		copy(s.window, s.window[s.wSize:s.wSize+s.strstart])
		if s.matches < 2 {
			s.matches++
		}
		have += s.wSize
		if s.insert > s.strstart {
			s.insert = s.strstart
		}
	}
	if have > s.availIn() {
		have = s.availIn()
	}
	if have != 0 {
		s.readBuf(s.window[s.strstart:], have)
		s.strstart += have
		s.insert += min(have, s.wSize-s.insert)
	}
	if s.highWater < uint64(s.strstart) {
		s.highWater = uint64(s.strstart)
	}
	have = uint(s.biValid+42) >> 3
	have = min(uint(s.pendingBufSize)-have, maxStored)
	minBlock = min(have, s.wSize)
	left = uint(int64(s.strstart) - s.blockStart)
	if left >= minBlock || ((left != 0 || flush == Finish) && flush != NoFlush && s.availIn() == 0 && left <= have) {
		l = min(left, have)
		last = 0
		if flush == Finish && s.availIn() == 0 && l == left {
			last = 1
		}
		s.trStoredBlock(s.window[s.blockStart:], int(l), int(last))
		s.blockStart += int64(l)
		s.flushPending()
	}
	if last != 0 {
		return finishStarted
	}
	return needMore
}

// flushBlock is FLUSH_BLOCK: it reports whether deflate must return for more output.
func (s *Deflater) flushBlock(last int) bool {
	s.flushBlockOnly(last)
	return s.availOut() == 0
}

func (s *Deflater) deflateFast(flush int) blockState {
	for {
		if s.lookahead < minLookahead {
			s.fillWindow()
			if s.lookahead < minLookahead && flush == NoFlush {
				return needMore
			}
			if s.lookahead == 0 {
				break
			}
		}
		hashHead := uint(0)
		if s.lookahead >= minMatch {
			if s.chromium {
				hashHead = s.insertChromium(s.strstart)
			} else {
				hashHead = s.insertZlib(s.strstart)
			}
		}
		if hashHead != 0 && s.strstart-hashHead <= s.maxDist() {
			s.matchLength = s.longestMatch(hashHead)
		}
		var bflush bool
		if s.matchLength >= minMatch {
			bflush = s.tallyDist(s.strstart-s.matchStart, s.matchLength-minMatch)
			s.lookahead -= s.matchLength
			if s.matchLength <= s.maxLazyMatch && s.lookahead >= minMatch {
				s.insertRun(s.strstart, s.matchLength-1, ^uint(0))
				s.strstart += s.matchLength
				s.matchLength = 0
			} else {
				s.strstart += s.matchLength
				s.matchLength = 0
				if !s.chromium {
					s.insH = uint(s.window[s.strstart])
					s.insH = s.updateHash(s.insH, s.window[s.strstart+1])
				}
			}
		} else {
			bflush = s.tallyLit(s.window[s.strstart])
			s.lookahead--
			s.strstart++
		}
		if bflush && s.flushBlock(0) {
			return needMore
		}
	}
	s.insert = min(s.strstart, minMatch-1)
	if flush == Finish {
		if s.flushBlock(1) {
			return finishStarted
		}
		return finishDone
	}
	if s.symNext != 0 && s.flushBlock(0) {
		return needMore
	}
	return blockDone
}

func (s *Deflater) deflateSlow(flush int) blockState {
	for {
		if s.lookahead < minLookahead {
			s.fillWindow()
			if s.lookahead < minLookahead && flush == NoFlush {
				return needMore
			}
			if s.lookahead == 0 {
				break
			}
		}
		hashHead := uint(0)
		if s.lookahead >= minMatch {
			if s.chromium {
				hashHead = s.insertChromium(s.strstart)
			} else {
				hashHead = s.insertZlib(s.strstart)
			}
		}
		s.prevLength, s.prevMatch = s.matchLength, s.matchStart
		s.matchLength = minMatch - 1
		if hashHead != 0 && s.prevLength < s.maxLazyMatch && s.strstart-hashHead <= s.maxDist() {
			s.matchLength = s.longestMatch(hashHead)
			if s.matchLength <= 5 && (s.strategy == Filtered || (s.matchLength == minMatch && s.strstart-s.matchStart > tooFar)) {
				s.matchLength = minMatch - 1
			}
		}
		if s.prevLength >= minMatch && s.matchLength <= s.prevLength {
			maxInsert := s.strstart + s.lookahead - minMatch
			bflush := s.tallyDist(s.strstart-1-s.prevMatch, s.prevLength-minMatch)
			s.lookahead -= s.prevLength - 1
			s.insertRun(s.strstart, s.prevLength-2, maxInsert)
			s.strstart += s.prevLength - 1
			s.prevLength = 0
			s.matchAvailable = false
			s.matchLength = minMatch - 1
			if bflush && s.flushBlock(0) {
				return needMore
			}
		} else if s.matchAvailable {
			if s.tallyLit(s.window[s.strstart-1]) {
				s.flushBlockOnly(0)
			}
			s.strstart++
			s.lookahead--
			if s.availOut() == 0 {
				return needMore
			}
		} else {
			s.matchAvailable = true
			s.strstart++
			s.lookahead--
		}
	}
	if s.matchAvailable {
		s.tallyLit(s.window[s.strstart-1])
		s.matchAvailable = false
	}
	s.insert = min(s.strstart, minMatch-1)
	if flush == Finish {
		if s.flushBlock(1) {
			return finishStarted
		}
		return finishDone
	}
	if s.symNext != 0 && s.flushBlock(0) {
		return needMore
	}
	return blockDone
}

func (s *Deflater) deflateRLE(flush int) blockState {
	for {
		if s.lookahead <= maxMatch {
			s.fillWindow()
			if s.lookahead <= maxMatch && flush == NoFlush {
				return needMore
			}
			if s.lookahead == 0 {
				break
			}
		}
		s.matchLength = 0
		if s.lookahead >= minMatch && s.strstart > 0 {
			win := s.window
			scan := s.strstart - 1
			prev := win[scan]
			if prev == win[scan+1] && prev == win[scan+2] && prev == win[scan+3] {
				scan += 3
				strend := s.strstart + maxMatch
				for {
					scan++
					if prev != win[scan] {
						break
					}
					scan++
					if prev != win[scan] {
						break
					}
					scan++
					if prev != win[scan] {
						break
					}
					scan++
					if prev != win[scan] {
						break
					}
					scan++
					if prev != win[scan] {
						break
					}
					scan++
					if prev != win[scan] {
						break
					}
					scan++
					if prev != win[scan] {
						break
					}
					scan++
					if prev != win[scan] || scan >= strend {
						break
					}
				}
				s.matchLength = maxMatch - (strend - scan)
				if s.matchLength > s.lookahead {
					s.matchLength = s.lookahead
				}
			}
		}
		var bflush bool
		if s.matchLength >= minMatch {
			bflush = s.tallyDist(1, s.matchLength-minMatch)
			s.lookahead -= s.matchLength
			s.strstart += s.matchLength
			s.matchLength = 0
		} else {
			bflush = s.tallyLit(s.window[s.strstart])
			s.lookahead--
			s.strstart++
		}
		if bflush && s.flushBlock(0) {
			return needMore
		}
	}
	s.insert = 0
	if flush == Finish {
		if s.flushBlock(1) {
			return finishStarted
		}
		return finishDone
	}
	if s.symNext != 0 && s.flushBlock(0) {
		return needMore
	}
	return blockDone
}

func (s *Deflater) deflateHuff(flush int) blockState {
	for {
		if s.lookahead == 0 {
			s.fillWindow()
			if s.lookahead == 0 {
				if flush == NoFlush {
					return needMore
				}
				break
			}
		}
		s.matchLength = 0
		bflush := s.tallyLit(s.window[s.strstart])
		s.lookahead--
		s.strstart++
		if bflush && s.flushBlock(0) {
			return needMore
		}
	}
	s.insert = 0
	if flush == Finish {
		if s.flushBlock(1) {
			return finishStarted
		}
		return finishDone
	}
	if s.symNext != 0 && s.flushBlock(0) {
		return needMore
	}
	return blockDone
}

// errReturn is ERR_RETURN: the code, left in msg as zlib's message for it.
func (s *Deflater) errReturn(ret int) int {
	s.msg = uint8(-ret)
	return ret
}

// Msg is the stream's message (z_stream's msg), empty when it has none.
func (s *Deflater) Msg() string {
	switch -int(s.msg) {
	case StreamError:
		return "stream error"
	case BufError:
		return "buffer error"
	}
	return ""
}

func rank(f int) int {
	r := f * 2
	if f > 4 {
		r -= 9
	}
	return r
}

// Deflate is deflate(): it compresses from in into out, and returns how much of each it used and
// zlib's return code.
func (s *Deflater) Deflate(in, out []byte, flush int) (nin, nout int, ret int) {
	s.in, s.inPos, s.out, s.outPos = in, 0, out, 0
	defer func() {
		nin, nout = s.inPos, s.outPos
		s.in, s.out = nil, nil
	}()
	if flush > Block || flush < 0 {
		return 0, 0, StreamError
	}
	if s.status == finishState && flush != Finish {
		return 0, 0, s.errReturn(StreamError)
	}
	if s.availOut() == 0 {
		return 0, 0, s.errReturn(BufError)
	}
	oldFlush := s.lastFlush
	s.lastFlush = flush
	if s.pending != 0 {
		s.flushPending()
		if s.availOut() == 0 {
			s.lastFlush = -1
			return 0, 0, OK
		}
	} else if s.availIn() == 0 && rank(flush) <= rank(oldFlush) && flush != Finish {
		return 0, 0, s.errReturn(BufError)
	}
	if s.status == finishState && s.availIn() != 0 {
		return 0, 0, s.errReturn(BufError)
	}
	if s.status == initState && s.wrap == 0 {
		s.status = busyState
	}
	if s.status == initState {
		header := uint(Deflated+((s.wBits-8)<<4)) << 8
		var levelFlags uint
		switch {
		case s.strategy >= HuffmanOnly || s.level < 2:
			levelFlags = 0
		case s.level < 6:
			levelFlags = 1
		case s.level == 6:
			levelFlags = 2
		default:
			levelFlags = 3
		}
		header |= levelFlags << 6
		if s.strstart != 0 {
			header |= presetDict
		}
		header += 31 - header%31
		s.putShortMSB(header)
		if s.strstart != 0 {
			s.putShortMSB(uint(s.Adler >> 16))
			s.putShortMSB(uint(s.Adler & 0xffff))
		}
		s.Adler = 1
		s.status = busyState
		s.flushPending()
		if s.pending != 0 {
			s.lastFlush = -1
			return 0, 0, OK
		}
	}
	if s.status == gzipState {
		s.Adler = 0
		s.putByte(31)
		s.putByte(139)
		s.putByte(8)
		for i := 0; i < 5; i++ {
			s.putByte(0)
		}
		switch {
		case s.level == 9:
			s.putByte(2)
		case s.strategy >= HuffmanOnly || s.level < 2:
			s.putByte(4)
		default:
			s.putByte(0)
		}
		s.putByte(osCode)
		s.status = busyState
		s.flushPending()
		if s.pending != 0 {
			s.lastFlush = -1
			return 0, 0, OK
		}
	}
	if s.availIn() != 0 || s.lookahead != 0 || (flush != NoFlush && s.status != finishState) {
		var bstate blockState
		switch {
		case s.level == 0:
			bstate = s.deflateStored(flush)
		case s.strategy == HuffmanOnly:
			bstate = s.deflateHuff(flush)
		case s.strategy == RLE:
			bstate = s.deflateRLE(flush)
		case configurationTable[s.level].fn == fnFast:
			bstate = s.deflateFast(flush)
		default:
			bstate = s.deflateSlow(flush)
		}
		if bstate == finishStarted || bstate == finishDone {
			s.status = finishState
		}
		if bstate == needMore || bstate == finishStarted {
			if s.availOut() == 0 {
				s.lastFlush = -1
			}
			return 0, 0, OK
		}
		if bstate == blockDone {
			if flush == PartialFlush {
				s.trAlign()
			} else if flush != Block {
				s.trStoredBlock(nil, 0, 0)
				if flush == FullFlush {
					s.clearHash()
					if s.lookahead == 0 {
						s.strstart = 0
						s.blockStart = 0
						s.insert = 0
					}
				}
			}
			s.flushPending()
			if s.availOut() == 0 {
				s.lastFlush = -1
				return 0, 0, OK
			}
		}
	}
	if flush != Finish {
		return 0, 0, OK
	}
	if s.wrap <= 0 {
		return 0, 0, StreamEnd
	}
	if s.wrap == 2 {
		s.putByte(byte(s.Adler))
		s.putByte(byte(s.Adler >> 8))
		s.putByte(byte(s.Adler >> 16))
		s.putByte(byte(s.Adler >> 24))
		s.putByte(byte(s.TotalIn))
		s.putByte(byte(s.TotalIn >> 8))
		s.putByte(byte(s.TotalIn >> 16))
		s.putByte(byte(s.TotalIn >> 24))
	} else {
		s.putShortMSB(uint(s.Adler >> 16))
		s.putShortMSB(uint(s.Adler & 0xffff))
	}
	s.flushPending()
	if s.wrap > 0 {
		s.wrap = -s.wrap
	}
	if s.pending != 0 {
		return 0, 0, OK
	}
	return 0, 0, StreamEnd
}
