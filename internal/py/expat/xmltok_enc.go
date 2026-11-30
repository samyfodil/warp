package expat

// The encodings of xmltok.c: their type tables, conversions to UTF-8, the detection of a document's
// encoding (initScan), the XML declaration parser and unknown (handler-defined) encodings. Each has
// a namespace-processing twin, whose table keeps ':' as BT_COLON.

func newSB(typ [256]byte, isUtf8 bool, multi multiKind, conv func(*encoding, []byte, int, int, []byte, int) (int, int, int)) *encoding {
	return &encoding{kind: kindSB, minBPC: 1, typ: typ, isUtf8: isUtf8, multi: multi, toUtf8: conv}
}

func join(lo [128]byte, hi []byte) (t [256]byte) {
	copy(t[:128], lo[:])
	copy(t[128:], hi)
	return
}

var (
	utf8Encoding           = newSB(join(asciiTab, utf8Tab[:]), true, multiUTF8, utf8ToUtf8)
	utf8EncodingNS         = newSB(join(asciiTabNS, utf8Tab[:]), true, multiUTF8, utf8ToUtf8)
	internalUtf8Encoding   = newSB(join(iasciiTab, utf8Tab[:]), true, multiUTF8, utf8ToUtf8)
	internalUtf8EncodingNS = newSB(join(iasciiTabNS, utf8Tab[:]), true, multiUTF8, utf8ToUtf8)
	latin1Encoding         = newSB(join(asciiTab, latin1Tab[:]), false, multiNone, latin1ToUtf8)
	latin1EncodingNS       = newSB(join(asciiTabNS, latin1Tab[:]), false, multiNone, latin1ToUtf8)
	asciiEncoding          = newSB(join(asciiTab, nil), true, multiNone, asciiToUtf8)
	asciiEncodingNS        = newSB(join(asciiTabNS, nil), true, multiNone, asciiToUtf8)
	little2Encoding        = &encoding{kind: kindLittle2, minBPC: 2, typ: join(asciiTab, latin1Tab[:]), isUtf16: true, toUtf8: little2ToUtf8}
	little2EncodingNS      = &encoding{kind: kindLittle2, minBPC: 2, typ: join(asciiTabNS, latin1Tab[:]), isUtf16: true, toUtf8: little2ToUtf8}
	big2Encoding           = &encoding{kind: kindBig2, minBPC: 2, typ: join(asciiTab, latin1Tab[:]), toUtf8: big2ToUtf8}
	big2EncodingNS         = &encoding{kind: kindBig2, minBPC: 2, typ: join(asciiTabNS, latin1Tab[:]), toUtf8: big2ToUtf8}
)

// trimToCompleteUtf8Characters is _INTERNAL_trim_to_complete_utf8_characters.
func trimToCompleteUtf8Characters(b []byte, from, fromLim int) int {
	walked := 0
	for ; fromLim > from; fromLim, walked = fromLim-1, walked+1 {
		prev := b[fromLim-1]
		switch {
		case prev&0xf8 == 0xf0:
			if walked+1 >= 4 {
				return fromLim + 4 - 1
			}
			walked = 0
		case prev&0xf0 == 0xe0:
			if walked+1 >= 3 {
				return fromLim + 3 - 1
			}
			walked = 0
		case prev&0xe0 == 0xc0:
			if walked+1 >= 2 {
				return fromLim + 2 - 1
			}
			walked = 0
		case prev&0x80 == 0:
			return fromLim
		}
	}
	return fromLim
}

// The conversions write b[from:fromLim] as UTF-8 into to[toPos:], returning the new positions and
// the enum XML_Convert_Result.

func utf8ToUtf8(_ *encoding, b []byte, from, fromLim int, to []byte, toPos int) (int, int, int) {
	inputIncomplete, outputExhausted := false, false
	if fromLim-from > len(to)-toPos {
		fromLim = from + len(to) - toPos
		outputExhausted = true
	}
	if lim := trimToCompleteUtf8Characters(b, from, fromLim); lim < fromLim {
		fromLim = lim
		inputIncomplete = true
	}
	n := copy(to[toPos:], b[from:fromLim])
	from += n
	toPos += n
	switch {
	case outputExhausted:
		return from, toPos, convertOutputExhausted
	case inputIncomplete:
		return from, toPos, convertInputIncomplete
	}
	return from, toPos, convertCompleted
}

func latin1ToUtf8(_ *encoding, b []byte, from, fromLim int, to []byte, toPos int) (int, int, int) {
	for {
		if from == fromLim {
			return from, toPos, convertCompleted
		}
		c := b[from]
		if c&0x80 != 0 {
			if len(to)-toPos < 2 {
				return from, toPos, convertOutputExhausted
			}
			to[toPos] = c>>6 | 0xc0
			to[toPos+1] = c&0x3f | 0x80
			toPos += 2
			from++
		} else {
			if toPos == len(to) {
				return from, toPos, convertOutputExhausted
			}
			to[toPos] = c
			toPos++
			from++
		}
	}
}

func asciiToUtf8(_ *encoding, b []byte, from, fromLim int, to []byte, toPos int) (int, int, int) {
	for from < fromLim && toPos < len(to) {
		to[toPos] = b[from]
		toPos++
		from++
	}
	if toPos == len(to) && from < fromLim {
		return from, toPos, convertOutputExhausted
	}
	return from, toPos, convertCompleted
}

func utf16ToUtf8(b []byte, from, fromLim int, to []byte, toPos int, little bool) (int, int, int) {
	get := func(p int) (lo, hi byte) {
		if little {
			return b[p], b[p+1]
		}
		return b[p+1], b[p]
	}
	fromLim = from + ((fromLim-from)>>1)<<1 // shrink to even
	for ; from < fromLim; from += 2 {
		lo, hi := get(from)
		switch {
		case hi == 0 && lo < 0x80:
			if toPos == len(to) {
				return from, toPos, convertOutputExhausted
			}
			to[toPos] = lo
			toPos++
		case hi <= 0x7:
			if len(to)-toPos < 2 {
				return from, toPos, convertOutputExhausted
			}
			to[toPos] = lo>>6 | hi<<2 | 0xc0
			to[toPos+1] = lo&0x3f | 0x80
			toPos += 2
		case hi >= 0xD8 && hi <= 0xDB:
			if len(to)-toPos < 4 {
				return from, toPos, convertOutputExhausted
			}
			if fromLim-from < 4 {
				return from, toPos, convertInputIncomplete
			}
			plane := int((hi&0x3)<<2|(lo>>6)&0x3) + 1
			to[toPos] = byte(plane>>2) | 0xf0
			to[toPos+1] = (lo>>2)&0xF | byte(plane&0x3)<<4 | 0x80
			from += 2
			lo2, hi2 := get(from)
			to[toPos+2] = (lo&0x3)<<4 | (hi2&0x3)<<2 | lo2>>6 | 0x80
			to[toPos+3] = lo2&0x3f | 0x80
			toPos += 4
		default:
			if len(to)-toPos < 3 {
				return from, toPos, convertOutputExhausted
			}
			to[toPos] = hi>>4 | 0xe0
			to[toPos+1] = (hi&0xf)<<2 | lo>>6 | 0x80
			to[toPos+2] = lo&0x3f | 0x80
			toPos += 3
		}
	}
	if from < fromLim {
		return from, toPos, convertInputIncomplete
	}
	return from, toPos, convertCompleted
}

func little2ToUtf8(_ *encoding, b []byte, from, fromLim int, to []byte, toPos int) (int, int, int) {
	return utf16ToUtf8(b, from, fromLim, to, toPos, true)
}

func big2ToUtf8(_ *encoding, b []byte, from, fromLim int, to []byte, toPos int) (int, int, int) {
	return utf16ToUtf8(b, from, fromLim, to, toPos, false)
}

// convert is XmlUtf8Convert.
func (e *encoding) convert(b []byte, from, fromLim int, to []byte, toPos int) (int, int, int) {
	if e.unk != nil {
		return e.unk.toUtf8(b, from, fromLim, to, toPos)
	}
	return e.toUtf8(e, b, from, fromLim, to, toPos)
}

func streqci(s1, s2 string) bool {
	if len(s1) != len(s2) {
		return false
	}
	for i := 0; i < len(s1); i++ {
		c1, c2 := s1[i], s2[i]
		if 'a' <= c1 && c1 <= 'z' {
			c1 -= 'a' - 'A'
		}
		if 'a' <= c2 && c2 <= 'z' {
			c2 -= 'a' - 'A'
		}
		if c1 != c2 {
			return false
		}
	}
	return true
}

func (e *encoding) toASCII(b []byte, ptr, end int) int {
	var buf [1]byte
	_, n, _ := e.convert(b, ptr, end, buf[:], 0)
	if n == 0 {
		return -1
	}
	return int(int8(buf[0]))
}

func isSpace(c int) bool {
	switch c {
	case 0x20, 0xD, 0xA, 0x9:
		return true
	}
	return false
}

// parsePseudoAttribute: ok when there is just optional white space (name < 0) or an S followed by
// name=val; next is *nextTokPtr.
func (e *encoding) parsePseudoAttribute(b []byte, ptr, end int) (ok bool, name, nameEnd, val, next int) {
	name = -1
	if ptr == end {
		return true, -1, 0, 0, ptr
	}
	if !isSpace(e.toASCII(b, ptr, end)) {
		return false, -1, 0, 0, ptr
	}
	for {
		ptr += e.minBPC
		if !isSpace(e.toASCII(b, ptr, end)) {
			break
		}
	}
	if ptr == end {
		return true, -1, 0, 0, ptr
	}
	name = ptr
	var c int
	for {
		c = e.toASCII(b, ptr, end)
		if c == -1 {
			return false, name, 0, 0, ptr
		}
		if c == '=' {
			nameEnd = ptr
			break
		}
		if isSpace(c) {
			nameEnd = ptr
			for {
				ptr += e.minBPC
				c = e.toASCII(b, ptr, end)
				if !isSpace(c) {
					break
				}
			}
			if c != '=' {
				return false, name, nameEnd, 0, ptr
			}
			break
		}
		ptr += e.minBPC
	}
	if ptr == name {
		return false, name, nameEnd, 0, ptr
	}
	ptr += e.minBPC
	c = e.toASCII(b, ptr, end)
	for isSpace(c) {
		ptr += e.minBPC
		c = e.toASCII(b, ptr, end)
	}
	if c != '"' && c != '\'' {
		return false, name, nameEnd, 0, ptr
	}
	open := c
	ptr += e.minBPC
	val = ptr
	for ; ; ptr += e.minBPC {
		c = e.toASCII(b, ptr, end)
		if c == open {
			break
		}
		if !('a' <= c && c <= 'z') && !('A' <= c && c <= 'Z') && !('0' <= c && c <= '9') &&
			c != '.' && c != '-' && c != '_' {
			return false, name, nameEnd, val, ptr
		}
	}
	return true, name, nameEnd, val, ptr + e.minBPC
}

// xmlDecl is what XmlParseXmlDecl reports through its out-parameters; a position is -1 when unset.
type xmlDecl struct {
	version, versionEnd int
	encodingName        int
	encoding            *encoding
	standalone          int
}

// parseXmlDecl is XmlParseXmlDecl (XmlParseXmlDeclNS when ns): ok, or the bad position.
func parseXmlDecl(ns, isGeneralTextEntity bool, enc *encoding, b []byte, ptr, end int, d *xmlDecl) (bool, int) {
	ptr += 5 * enc.minBPC
	end -= 2 * enc.minBPC
	ok, name, nameEnd, val, next := enc.parsePseudoAttribute(b, ptr, end)
	ptr = next
	if !ok || name < 0 {
		return false, ptr
	}
	if !enc.nameMatchesASCII(b, name, nameEnd, "version") {
		if !isGeneralTextEntity {
			return false, name
		}
	} else {
		d.version = val
		d.versionEnd = ptr
		ok, name, nameEnd, val, next = enc.parsePseudoAttribute(b, ptr, end)
		ptr = next
		if !ok {
			return false, ptr
		}
		if name < 0 {
			if isGeneralTextEntity {
				// a TextDecl must have an EncodingDecl
				return false, ptr
			}
			return true, 0
		}
	}
	if enc.nameMatchesASCII(b, name, nameEnd, "encoding") {
		c := enc.toASCII(b, val, end)
		if !('a' <= c && c <= 'z') && !('A' <= c && c <= 'Z') {
			return false, val
		}
		d.encodingName = val
		d.encoding = findEncoding(ns, enc, b, val, ptr-enc.minBPC)
		ok, name, nameEnd, val, next = enc.parsePseudoAttribute(b, ptr, end)
		ptr = next
		if !ok {
			return false, ptr
		}
		if name < 0 {
			return true, 0
		}
	}
	if !enc.nameMatchesASCII(b, name, nameEnd, "standalone") || isGeneralTextEntity {
		return false, name
	}
	switch {
	case enc.nameMatchesASCII(b, val, ptr-enc.minBPC, "yes"):
		d.standalone = 1
	case enc.nameMatchesASCII(b, val, ptr-enc.minBPC, "no"):
		d.standalone = 0
	default:
		return false, val
	}
	for isSpace(enc.toASCII(b, ptr, end)) {
		ptr += enc.minBPC
	}
	if ptr != end {
		return false, ptr
	}
	return true, 0
}

// The encoding indices of getEncodingIndex.
const (
	unknownEnc  = -1
	iso88591Enc = iota - 1
	usASCIIEnc
	utf8Enc
	utf16Enc
	utf16BEEnc
	utf16LEEnc
	noEnc
)

var encodingNames = []string{"ISO-8859-1", "US-ASCII", "UTF-8", "UTF-16", "UTF-16BE", "UTF-16LE"}

// getEncodingIndex: name is nil for no name.
func getEncodingIndex(name *string) int {
	if name == nil {
		return noEnc
	}
	for i, n := range encodingNames {
		if streqci(*name, n) {
			return i
		}
	}
	return unknownEnc
}

func encodings(ns bool) []*encoding {
	if ns {
		return []*encoding{latin1EncodingNS, asciiEncodingNS, utf8EncodingNS, big2EncodingNS, big2EncodingNS, little2EncodingNS, utf8EncodingNS}
	}
	return []*encoding{latin1Encoding, asciiEncoding, utf8Encoding, big2Encoding, big2Encoding, little2Encoding, utf8Encoding}
}

// initScan detects the encoding: the init encoding's index is that of the externally specified
// encoding, and state is contentState for an external text entity, prologState otherwise.
func (e *encoding) initScan(state int, b []byte, ptr, end int) (int, int) {
	table := encodings(e.ns)
	if ptr >= end {
		return tokNone, ptr
	}
	switch {
	case ptr+1 == end:
		// Only a single byte is available for auto-detection, so this is an external text entity.
		switch e.initIndex {
		case utf16Enc, utf16LEEnc, utf16BEEnc:
			return tokPartial, ptr
		}
		switch b[ptr] {
		case 0xFE, 0xFF, 0xEF:
			if e.initIndex == iso88591Enc && state == contentState {
				break
			}
			return tokPartial, ptr
		case 0x00, 0x3C:
			return tokPartial, ptr
		}
	default:
		switch int(b[ptr])<<8 | int(b[ptr+1]) {
		case 0xFEFF:
			if e.initIndex == iso88591Enc && state == contentState {
				break
			}
			*e.encPtr = table[utf16BEEnc]
			return tokBOM, ptr + 2
		case 0x3C00:
			if (e.initIndex == utf16BEEnc || e.initIndex == utf16Enc) && state == contentState {
				break
			}
			*e.encPtr = table[utf16LEEnc]
			return (*e.encPtr).tok(state, b, ptr, end)
		case 0xFFFE:
			if e.initIndex == iso88591Enc && state == contentState {
				break
			}
			*e.encPtr = table[utf16LEEnc]
			return tokBOM, ptr + 2
		case 0xEFBB:
			// Maybe a UTF-8 BOM (EF BB BF). Under an external ISO-8859-1 or UTF-16 encoding in an
			// external text entity, it may be legal data.
			if state == contentState {
				switch e.initIndex {
				case iso88591Enc, utf16BEEnc, utf16LEEnc, utf16Enc:
					goto fallback
				}
			}
			if ptr+2 == end {
				return tokPartial, ptr
			}
			if b[ptr+2] == 0xBF {
				*e.encPtr = table[utf8Enc]
				return tokBOM, ptr + 3
			}
		default:
			if b[ptr] == 0 {
				// 0 is not a legal data character, and a document entity can only start with ASCII
				// characters, so this can only fail to be big-endian UTF-16 in an external parsed
				// general entity labelled UTF-16LE.
				if state == contentState && e.initIndex == utf16LEEnc {
					break
				}
				*e.encPtr = table[utf16BEEnc]
				return (*e.encPtr).tok(state, b, ptr, end)
			} else if b[ptr+1] == 0 {
				if state == contentState {
					break
				}
				*e.encPtr = table[utf16LEEnc]
				return (*e.encPtr).tok(state, b, ptr, end)
			}
		}
	}
fallback:
	*e.encPtr = table[e.initIndex]
	return (*e.encPtr).tok(state, b, ptr, end)
}

// initEncoding is XmlInitEncoding (XmlInitEncodingNS): false for an unrecognized name.
func initEncoding(ns bool, p *encoding, encPtr **encoding, name *string) bool {
	i := getEncodingIndex(name)
	if i == unknownEnc {
		return false
	}
	*p = encoding{isInit: true, initIndex: i, encPtr: encPtr, ns: ns, minBPC: 1}
	*encPtr = p
	return true
}

// findEncoding is the encodingFinder of XmlParseXmlDecl: the encoding the declaration names, or
// nil for one it does not know.
func findEncoding(ns bool, enc *encoding, b []byte, ptr, end int) *encoding {
	const encodingMax = 128
	var buf [encodingMax - 1]byte
	from, n, _ := enc.convert(b, ptr, end, buf[:], 0)
	if from != end {
		return nil
	}
	name := string(buf[:n])
	if streqci(name, "UTF-16") && enc.minBPC == 2 {
		return enc
	}
	i := getEncodingIndex(&name)
	if i == unknownEnc {
		return nil
	}
	return encodings(ns)[i]
}

// unknownEncoding is struct unknown_encoding: a 256-entry table from an unknown-encoding handler,
// with a converter for its multi-byte sequences.
type unknownEncoding struct {
	enc     *encoding
	convert func(b []byte, p int) int
	utf8    [256][4]byte
}

func (u *unknownEncoding) isName(b []byte, p int) bool {
	c := u.convert(b, p)
	if c&^0xFFFF != 0 {
		return false
	}
	return ucs2Naming(namePages[:], byte(c>>8), byte(c))
}

func (u *unknownEncoding) isNmstrt(b []byte, p int) bool {
	c := u.convert(b, p)
	if c&^0xFFFF != 0 {
		return false
	}
	return ucs2Naming(nmstrtPages[:], byte(c>>8), byte(c))
}

func (u *unknownEncoding) isInvalid(b []byte, p int) bool {
	c := u.convert(b, p)
	return c&^0xFFFF != 0 || checkCharRefNumber(c) < 0
}

func (u *unknownEncoding) toUtf8(b []byte, from, fromLim int, to []byte, toPos int) (int, int, int) {
	var buf [utf8EncodeMax]byte
	for {
		if from == fromLim {
			return from, toPos, convertCompleted
		}
		utf8 := u.utf8[b[from]][:]
		n := int(utf8[0])
		utf8 = utf8[1:]
		if n == 0 {
			c := u.convert(b, from)
			n = utf8Encode(c, buf[:])
			if n > len(to)-toPos {
				return from, toPos, convertOutputExhausted
			}
			utf8 = buf[:]
			from += int(u.enc.typ[b[from]]) - (btLead2 - 2)
		} else {
			if n > len(to)-toPos {
				return from, toPos, convertOutputExhausted
			}
			from++
		}
		toPos += copy(to[toPos:], utf8[:n])
	}
}

// initUnknownEncoding is XmlInitUnknownEncoding (XmlInitUnknownEncodingNS): nil when the table is
// unusable.
func initUnknownEncoding(ns bool, table *[256]int, convert func(b []byte, p int) int) *encoding {
	e := &encoding{kind: kindSB, minBPC: 1, typ: latin1Encoding.typ, multi: multiNone, toUtf8: latin1ToUtf8}
	u := &unknownEncoding{enc: e, convert: convert}
	for i := 0; i < 128; i++ {
		if latin1Encoding.typ[i] != btOther && latin1Encoding.typ[i] != btNonxml && table[i] != i {
			return nil
		}
	}
	for i := 0; i < 256; i++ {
		c := table[i]
		switch {
		case c == -1:
			e.typ[i] = btMalform
			u.utf8[i][0] = 1
			u.utf8[i][1] = 0
		case c < 0:
			if c < -4 {
				return nil
			}
			// Multi-byte sequences need a converter function.
			if convert == nil {
				return nil
			}
			e.typ[i] = byte(btLead2 - (c + 2))
			u.utf8[i][0] = 0
		case c < 0x80:
			if latin1Encoding.typ[c] != btOther && latin1Encoding.typ[c] != btNonxml && c != i {
				return nil
			}
			e.typ[i] = latin1Encoding.typ[c]
			u.utf8[i][0] = 1
			u.utf8[i][1] = byte(c)
		case checkCharRefNumber(c) < 0:
			e.typ[i] = btNonxml
			u.utf8[i][0] = 1
			u.utf8[i][1] = 0
		default:
			if c > 0xFFFF {
				return nil
			}
			switch {
			case ucs2Naming(nmstrtPages[:], byte(c>>8), byte(c)):
				e.typ[i] = btNmstrt
			case ucs2Naming(namePages[:], byte(c>>8), byte(c)):
				e.typ[i] = btName
			default:
				e.typ[i] = btOther
			}
			u.utf8[i][0] = byte(utf8Encode(c, u.utf8[i][1:]))
		}
	}
	if convert != nil {
		e.multi = multiUnknown
	}
	e.unk = u
	if ns {
		e.typ[':'] = btColon
	}
	return e
}
