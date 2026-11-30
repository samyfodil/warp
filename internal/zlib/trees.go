package zlib

import (
	"encoding/binary"
	"math/bits"
)

// trees.c: the Huffman trees of a deflate block, their encoding, and the bit output.

const (
	lengthCodes = 29
	literals    = 256
	lCodes      = literals + 1 + lengthCodes
	dCodes      = 30
	blCodes     = 19
	heapSize    = 2*lCodes + 1
	maxBLBits   = 7
	endBlock    = 256
	rep3to6     = 16
	repz3to10   = 17
	repz11to138 = 18
	bufSize     = 16

	storedBlock = 0
	staticTrees = 1
	dynTrees    = 2
	smallest    = 1
)

var (
	extraLbits  = [lengthCodes]int{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 0}
	extraDbits  = [dCodes]int{0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13}
	extraBlbits = [blCodes]int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 3, 7}
	blOrder     = [blCodes]int{16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15}
)

// ctData is ct_data: freq or code, and dad or len.
type ctData struct {
	fc, dl uint16
}

var (
	staticLtree [lCodes + 2]ctData
	staticDtree [dCodes]ctData
	distCode    [512]uint8
	lengthCode  [256]uint8
	baseLength  [lengthCodes]int
	baseDist    [dCodes]int
)

type staticTreeDesc struct {
	tree      []ctData
	extraBits []int
	extraBase int
	elems     int
	maxLength int
}

var (
	staticLDesc  = staticTreeDesc{staticLtree[:], extraLbits[:], literals + 1, lCodes, maxBits}
	staticDDesc  = staticTreeDesc{staticDtree[:], extraDbits[:], 0, dCodes, maxBits}
	staticBLDesc = staticTreeDesc{nil, extraBlbits[:], 0, blCodes, maxBLBits}
)

// treeDesc is tree_desc; kind names its tree: literal/length, distance or bit length.
type treeDesc struct {
	maxCode int
	kind    int
}

var statDescs = [3]*staticTreeDesc{&staticLDesc, &staticDDesc, &staticBLDesc}

func (s *Deflater) dynTree(d *treeDesc) []ctData {
	switch d.kind {
	case 0:
		return s.dynLtree[:]
	case 1:
		return s.dynDtree[:]
	}
	return s.blTree[:]
}

func init() {
	length := 0
	var code int
	for code = 0; code < lengthCodes-1; code++ {
		baseLength[code] = length
		for n := 0; n < 1<<extraLbits[code]; n++ {
			lengthCode[length] = uint8(code)
			length++
		}
	}
	lengthCode[length-1] = uint8(code)
	dist := 0
	for code = 0; code < 16; code++ {
		baseDist[code] = dist
		for n := 0; n < 1<<extraDbits[code]; n++ {
			distCode[dist] = uint8(code)
			dist++
		}
	}
	dist >>= 7
	for ; code < dCodes; code++ {
		baseDist[code] = dist << 7
		for n := 0; n < 1<<(extraDbits[code]-7); n++ {
			distCode[256+dist] = uint8(code)
			dist++
		}
	}
	var blCount [maxBits + 1]uint16
	n := 0
	for ; n <= 143; n++ {
		staticLtree[n].dl = 8
		blCount[8]++
	}
	for ; n <= 255; n++ {
		staticLtree[n].dl = 9
		blCount[9]++
	}
	for ; n <= 279; n++ {
		staticLtree[n].dl = 7
		blCount[7]++
	}
	for ; n <= 287; n++ {
		staticLtree[n].dl = 8
		blCount[8]++
	}
	genCodes(staticLtree[:], lCodes+1, blCount[:])
	for n = 0; n < dCodes; n++ {
		staticDtree[n].dl = 5
		staticDtree[n].fc = uint16(biReverse(uint(n), 5))
	}
}

func dCode(dist uint) uint8 {
	if dist < 256 {
		return distCode[dist]
	}
	return distCode[256+(dist>>7)]
}

func biReverse(code uint, length int) uint {
	var res uint
	for {
		res |= code & 1
		code >>= 1
		res <<= 1
		length--
		if length <= 0 {
			break
		}
	}
	return res >> 1
}

func genCodes(tree []ctData, maxCode int, blCount []uint16) {
	var nextCode [maxBits + 1]uint16
	code := uint(0)
	for b := 1; b <= maxBits; b++ {
		code = (code + uint(blCount[b-1])) << 1
		nextCode[b] = uint16(code)
	}
	for n := 0; n <= maxCode; n++ {
		l := int(tree[n].dl)
		if l == 0 {
			continue
		}
		tree[n].fc = bits.Reverse16(nextCode[l]) >> (16 - l)
		nextCode[l]++
	}
}

func (s *Deflater) trInit() {
	s.lDesc = treeDesc{kind: 0}
	s.dDesc = treeDesc{kind: 1}
	s.blDesc = treeDesc{kind: 2}
	s.biBuf = 0
	s.biValid = 0
	s.initBlock()
}

func (s *Deflater) initBlock() {
	for n := 0; n < lCodes; n++ {
		s.dynLtree[n].fc = 0
	}
	for n := 0; n < dCodes; n++ {
		s.dynDtree[n].fc = 0
	}
	for n := 0; n < blCodes; n++ {
		s.blTree[n].fc = 0
	}
	s.dynLtree[endBlock].fc = 1
	s.optLen, s.staticLen = 0, 0
	s.symNext, s.matches = 0, 0
}

// downheap is pqdownheap over node keys: a node's frequency over its depth, so that comparing keys is
// zlib's smaller(), the lower frequency first and on a tie the shallower node.
func downheap(heap []int, heapLen int, key *[heapSize]uint32, k int) {
	v := heap[k]
	kv := key[v]
	for j := k << 1; j <= heapLen; j <<= 1 {
		if j < heapLen && key[heap[j+1]] <= key[heap[j]] {
			j++
		}
		if kv <= key[heap[j]] {
			break
		}
		heap[k] = heap[j]
		k = j
	}
	heap[k] = v
}

func (s *Deflater) genBitlen(desc *treeDesc) {
	tree := s.dynTree(desc)
	maxCode := desc.maxCode
	sd := statDescs[desc.kind]
	stree := sd.tree
	extra := sd.extraBits
	base := sd.extraBase
	maxLength := sd.maxLength
	overflow := 0
	for bits := 0; bits <= maxBits; bits++ {
		s.blCount[bits] = 0
	}
	tree[s.heap[s.heapMax]].dl = 0
	h := s.heapMax + 1
	for ; h < heapSize; h++ {
		n := s.heap[h]
		bits := int(tree[tree[n].dl].dl) + 1
		if bits > maxLength {
			bits = maxLength
			overflow++
		}
		tree[n].dl = uint16(bits)
		if n > maxCode {
			continue
		}
		s.blCount[bits]++
		xbits := 0
		if n >= base {
			xbits = extra[n-base]
		}
		f := uint64(tree[n].fc)
		s.optLen += f * uint64(bits+xbits)
		if stree != nil {
			s.staticLen += f * uint64(int(stree[n].dl)+xbits)
		}
	}
	if overflow == 0 {
		return
	}
	for {
		bits := maxLength - 1
		for s.blCount[bits] == 0 {
			bits--
		}
		s.blCount[bits]--
		s.blCount[bits+1] += 2
		s.blCount[maxLength]--
		overflow -= 2
		if overflow <= 0 {
			break
		}
	}
	for bits := maxLength; bits != 0; bits-- {
		n := int(s.blCount[bits])
		for n != 0 {
			h--
			m := s.heap[h]
			if m > maxCode {
				continue
			}
			if int(tree[m].dl) != bits {
				s.optLen += uint64(bits-int(tree[m].dl)) * uint64(tree[m].fc)
				tree[m].dl = uint16(bits)
			}
			n--
		}
	}
}

func (s *Deflater) buildTree(desc *treeDesc) {
	tree := s.dynTree(desc)
	stree := statDescs[desc.kind].tree
	elems := statDescs[desc.kind].elems
	key := &s.key
	heap := s.heap[:]
	maxCode, heapLen := -1, 0
	for n := 0; n < elems; n++ {
		if tree[n].fc != 0 {
			heapLen++
			heap[heapLen] = n
			maxCode = n
			key[n] = uint32(tree[n].fc) << 8
		} else {
			tree[n].dl = 0
		}
	}
	for heapLen < 2 {
		var node int
		if maxCode < 2 {
			maxCode++
			node = maxCode
		}
		heapLen++
		heap[heapLen] = node
		tree[node].fc = 1
		key[node] = 1 << 8
		s.optLen--
		if stree != nil {
			s.staticLen -= uint64(stree[node].dl)
		}
	}
	desc.maxCode = maxCode
	for n := heapLen / 2; n >= 1; n-- {
		downheap(heap, heapLen, key, n)
	}
	heapMax := heapSize
	node := elems
	for {
		n := heap[smallest]
		heap[smallest] = heap[heapLen]
		heapLen--
		downheap(heap, heapLen, key, smallest)
		m := heap[smallest]
		heapMax--
		heap[heapMax] = n
		heapMax--
		heap[heapMax] = m
		tree[node].fc = tree[n].fc + tree[m].fc
		key[node] = uint32(tree[node].fc)<<8 | max(key[n]&0xff, key[m]&0xff) + 1
		tree[n].dl, tree[m].dl = uint16(node), uint16(node)
		heap[smallest] = node
		node++
		downheap(heap, heapLen, key, smallest)
		if heapLen < 2 {
			break
		}
	}
	heapMax--
	heap[heapMax] = heap[smallest]
	s.heapLen, s.heapMax = heapLen, heapMax
	s.genBitlen(desc)
	genCodes(tree, maxCode, s.blCount[:])
}

func (s *Deflater) scanTree(tree []ctData, maxCode int) {
	prevlen := -1
	nextlen := int(tree[0].dl)
	count := 0
	maxCount, minCount := 7, 4
	if nextlen == 0 {
		maxCount, minCount = 138, 3
	}
	tree[maxCode+1].dl = 0xffff
	for n := 0; n <= maxCode; n++ {
		curlen := nextlen
		nextlen = int(tree[n+1].dl)
		count++
		if count < maxCount && curlen == nextlen {
			continue
		} else if count < minCount {
			s.blTree[curlen].fc += uint16(count)
		} else if curlen != 0 {
			if curlen != prevlen {
				s.blTree[curlen].fc++
			}
			s.blTree[rep3to6].fc++
		} else if count <= 10 {
			s.blTree[repz3to10].fc++
		} else {
			s.blTree[repz11to138].fc++
		}
		count = 0
		prevlen = curlen
		if nextlen == 0 {
			maxCount, minCount = 138, 3
		} else if curlen == nextlen {
			maxCount, minCount = 6, 3
		} else {
			maxCount, minCount = 7, 4
		}
	}
}

func (s *Deflater) sendTree(tree []ctData, maxCode int) {
	prevlen := -1
	nextlen := int(tree[0].dl)
	count := 0
	maxCount, minCount := 7, 4
	if nextlen == 0 {
		maxCount, minCount = 138, 3
	}
	for n := 0; n <= maxCode; n++ {
		curlen := nextlen
		nextlen = int(tree[n+1].dl)
		count++
		if count < maxCount && curlen == nextlen {
			continue
		} else if count < minCount {
			for ; count != 0; count-- {
				s.sendCode(curlen, s.blTree[:])
			}
		} else if curlen != 0 {
			if curlen != prevlen {
				s.sendCode(curlen, s.blTree[:])
				count--
			}
			s.sendCode(rep3to6, s.blTree[:])
			s.sendBits(uint(count-3), 2)
		} else if count <= 10 {
			s.sendCode(repz3to10, s.blTree[:])
			s.sendBits(uint(count-3), 3)
		} else {
			s.sendCode(repz11to138, s.blTree[:])
			s.sendBits(uint(count-11), 7)
		}
		count = 0
		prevlen = curlen
		if nextlen == 0 {
			maxCount, minCount = 138, 3
		} else if curlen == nextlen {
			maxCount, minCount = 6, 3
		} else {
			maxCount, minCount = 7, 4
		}
	}
}

func (s *Deflater) buildBLTree() int {
	s.scanTree(s.dynLtree[:], s.lDesc.maxCode)
	s.scanTree(s.dynDtree[:], s.dDesc.maxCode)
	s.buildTree(&s.blDesc)
	maxBlindex := blCodes - 1
	for ; maxBlindex >= 3; maxBlindex-- {
		if s.blTree[blOrder[maxBlindex]].dl != 0 {
			break
		}
	}
	s.optLen += 3*(uint64(maxBlindex)+1) + 5 + 5 + 4
	return maxBlindex
}

func (s *Deflater) sendAllTrees(lcodes, dcodes, blcodes int) {
	s.sendBits(uint(lcodes-257), 5)
	s.sendBits(uint(dcodes-1), 5)
	s.sendBits(uint(blcodes-4), 4)
	for rank := 0; rank < blcodes; rank++ {
		s.sendBits(uint(s.blTree[blOrder[rank]].dl), 3)
	}
	s.sendTree(s.dynLtree[:], lcodes-1)
	s.sendTree(s.dynDtree[:], dcodes-1)
}

func (s *Deflater) trStoredBlock(buf []byte, storedLen int, last int) {
	s.sendBits(uint(storedBlock<<1+last), 3)
	s.biWindup()
	s.putShort(uint16(storedLen))
	s.putShort(^uint16(storedLen))
	if storedLen != 0 {
		copy(s.pendingBuf[s.pending:], buf[:storedLen])
	}
	s.pending += storedLen
}

func (s *Deflater) trFlushBits() { s.biFlush() }

func (s *Deflater) trAlign() {
	s.sendBits(staticTrees<<1, 3)
	s.sendCode(endBlock, staticLtree[:])
	s.biFlush()
}

// compressBlock is compress_block. It collects bits 64 at a time and writes them two bytes at a
// time, so pending and the bit buffer end where send_bits leaves them.
func (s *Deflater) compressBlock(ltree, dtree []ctData) {
	acc, n := uint64(s.biBuf), uint(s.biValid)
	pb, pending := s.pendingBuf, s.pending
	put := func(code, length uint) {
		acc |= uint64(code) << n
		n += length
		if n > 48 {
			binary.LittleEndian.PutUint32(pb[pending:], uint32(acc))
			pending += 4
			acc >>= 32
			n -= 32
		}
	}
	sym := s.symBuf[:s.symNext]
	for sx := 0; sx+2 < len(sym); sx += 3 {
		dist := uint(sym[sx]) | uint(sym[sx+1])<<8
		lc := uint(sym[sx+2])
		if dist == 0 {
			put(uint(ltree[lc].fc), uint(ltree[lc].dl))
			continue
		}
		code := uint(lengthCode[lc])
		c := &ltree[code+literals+1]
		put(uint(c.fc), uint(c.dl))
		if extra := extraLbits[code]; extra != 0 {
			put(lc-uint(baseLength[code]), uint(extra))
		}
		dist--
		code = uint(dCode(dist))
		put(uint(dtree[code].fc), uint(dtree[code].dl))
		if extra := extraDbits[code]; extra != 0 {
			put(dist-uint(baseDist[code]), uint(extra))
		}
	}
	put(uint(ltree[endBlock].fc), uint(ltree[endBlock].dl))
	for n > 16 {
		binary.LittleEndian.PutUint16(pb[pending:], uint16(acc))
		pending += 2
		acc >>= 16
		n -= 16
	}
	s.biBuf, s.biValid, s.pending = uint16(acc), int(n), pending
}

// trFlushBlock is _tr_flush_block: buf is window[blockStart:], or nil when blockStart < 0.
func (s *Deflater) trFlushBlock(buf []byte, storedLen int, last int) {
	var optLenb, staticLenb uint64
	maxBlindex := 0
	if s.level > 0 {
		s.buildTree(&s.lDesc)
		s.buildTree(&s.dDesc)
		maxBlindex = s.buildBLTree()
		optLenb = (s.optLen + 3 + 7) >> 3
		staticLenb = (s.staticLen + 3 + 7) >> 3
		if staticLenb <= optLenb || s.strategy == Fixed {
			optLenb = staticLenb
		}
	} else {
		optLenb = uint64(storedLen) + 5
		staticLenb = optLenb
	}
	if uint64(storedLen)+4 <= optLenb && buf != nil {
		s.trStoredBlock(buf, storedLen, last)
	} else if staticLenb == optLenb {
		s.sendBits(uint(staticTrees<<1+last), 3)
		s.compressBlock(staticLtree[:], staticDtree[:])
	} else {
		s.sendBits(uint(dynTrees<<1+last), 3)
		s.sendAllTrees(s.lDesc.maxCode+1, s.dDesc.maxCode+1, maxBlindex+1)
		s.compressBlock(s.dynLtree[:], s.dynDtree[:])
	}
	s.initBlock()
	if last != 0 {
		s.biWindup()
	}
}

func (s *Deflater) tallyLit(c byte) bool {
	s.symBuf[s.symNext] = 0
	s.symBuf[s.symNext+1] = 0
	s.symBuf[s.symNext+2] = c
	s.symNext += 3
	s.dynLtree[c].fc++
	return s.symNext == s.symEnd
}

func (s *Deflater) tallyDist(distance uint, length uint) bool {
	l := uint8(length)
	dist := uint16(distance)
	s.symBuf[s.symNext] = uint8(dist)
	s.symBuf[s.symNext+1] = uint8(dist >> 8)
	s.symBuf[s.symNext+2] = l
	s.symNext += 3
	dist--
	s.dynLtree[int(lengthCode[l])+literals+1].fc++
	s.dynDtree[dCode(uint(dist))].fc++
	return s.symNext == s.symEnd
}

func (s *Deflater) putByte(b byte) {
	s.pendingBuf[s.pending] = b
	s.pending++
}

func (s *Deflater) putShort(w uint16) {
	s.putByte(byte(w))
	s.putByte(byte(w >> 8))
}

func (s *Deflater) putShortMSB(b uint) {
	s.putByte(byte(b >> 8))
	s.putByte(byte(b))
}

func (s *Deflater) sendBits(value uint, length int) {
	if s.biValid > bufSize-length {
		val := uint16(value)
		s.biBuf |= val << s.biValid
		s.putShort(s.biBuf)
		s.biBuf = val >> (bufSize - s.biValid)
		s.biValid += length - bufSize
	} else {
		s.biBuf |= uint16(value) << s.biValid
		s.biValid += length
	}
}

func (s *Deflater) sendCode(c int, tree []ctData) { s.sendBits(uint(tree[c].fc), int(tree[c].dl)) }

func (s *Deflater) biFlush() {
	if s.biValid == 16 {
		s.putShort(s.biBuf)
		s.biBuf = 0
		s.biValid = 0
	} else if s.biValid >= 8 {
		s.putByte(byte(s.biBuf))
		s.biBuf >>= 8
		s.biValid -= 8
	}
}

func (s *Deflater) biWindup() {
	if s.biValid > 8 {
		s.putShort(s.biBuf)
	} else if s.biValid > 0 {
		s.putByte(byte(s.biBuf))
	}
	s.biBuf = 0
	s.biValid = 0
}
