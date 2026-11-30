package expat

// The tokenizer: xmltok.h, xmltok.c and xmltok_impl.c. xmltok_impl.c is a template the C build
// instantiates three times through macros (single-byte encodings, UTF-16LE, UTF-16BE); here it is
// one set of scanners over an encoding whose kind selects the per-character primitives. A C
// `const char *` into the buffer is an index into b, and a scanner returns its token with the
// position *nextTokPtr would hold.

// Token types (xmltok.h).
const (
	tokTrailingRsqb         = -5
	tokNone                 = -4
	tokTrailingCR           = -3
	tokPartialChar          = -2
	tokPartial              = -1
	tokInvalid              = 0
	tokStartTagWithAtts     = 1
	tokStartTagNoAtts       = 2
	tokEmptyElementWithAtts = 3
	tokEmptyElementNoAtts   = 4
	tokEndTag               = 5
	tokDataChars            = 6
	tokDataNewline          = 7
	tokCdataSectOpen        = 8
	tokEntityRef            = 9
	tokCharRef              = 10
	tokPI                   = 11
	tokXMLDecl              = 12
	tokComment              = 13
	tokBOM                  = 14
	tokPrologS              = 15
	tokDeclOpen             = 16
	tokDeclClose            = 17
	tokName                 = 18
	tokNmtoken              = 19
	tokPoundName            = 20
	tokOr                   = 21
	tokPercent              = 22
	tokOpenParen            = 23
	tokCloseParen           = 24
	tokOpenBracket          = 25
	tokCloseBracket         = 26
	tokLiteral              = 27
	tokParamEntityRef       = 28
	tokInstanceStart        = 29
	tokNameQuestion         = 30
	tokNameAsterisk         = 31
	tokNamePlus             = 32
	tokCondSectOpen         = 33
	tokCondSectClose        = 34
	tokCloseParenQuestion   = 35
	tokCloseParenAsterisk   = 36
	tokCloseParenPlus       = 37
	tokComma                = 38
	tokAttributeValueS      = 39
	tokCdataSectClose       = 40
	tokPrefixedName         = 41
	tokIgnoreSect           = 42
)

// Scanner states and literal types.
const (
	prologState = iota
	contentState
	cdataSectionState
	ignoreSectionState
)

const (
	attributeValueLiteral = iota
	entityValueLiteral
)

const utf8EncodeMax = 4

// position is POSITION: the first line and column are 0.
type position struct {
	lineNumber, columnNumber uint64
}

// attribute is ATTRIBUTE: offsets of a start tag's attribute name and value.
type attribute struct {
	name, valuePtr, valueEnd int
	normalized               bool
}

// Results of a conversion to UTF-8 (enum XML_Convert_Result).
const (
	convertCompleted = iota
	convertInputIncomplete
	convertOutputExhausted
)

type encKind uint8

const (
	kindSB encKind = iota // a single-byte or UTF-8 encoding: struct normal_encoding
	kindLittle2
	kindBig2
)

// encoding is ENCODING with its struct normal_encoding (or unknown_encoding) extension.
type encoding struct {
	kind    encKind
	minBPC  int
	typ     [256]byte
	isUtf8  bool
	isUtf16 bool
	// multi selects isName2..isInvalid4: the UTF-8 checks, an unknown encoding's converter, or none
	// (latin1, ASCII and UTF-16, whose type tables never yield a lead byte that reaches them).
	multi  multiKind
	toUtf8 func(e *encoding, b []byte, from, fromLim int, to []byte, toPos int) (int, int, int)

	unk *unknownEncoding

	// An INIT_ENCODING: the scanners detect the real encoding and set *encPtr to it.
	isInit    bool
	initIndex int
	encPtr    **encoding
	ns        bool
}

type multiKind uint8

const (
	multiNone multiKind = iota
	multiUTF8
	multiUnknown
)

func leadN(bt int) int { return bt - btLead2 + 2 }

func ucs2Naming(pages []uint8, hi, lo byte) bool {
	return namingBitmap[(int(pages[hi])<<3)+int(lo>>5)]&(1<<(lo&0x1F)) != 0
}

func utf8Naming2(pages []uint8, b []byte, p int) bool {
	return namingBitmap[(int(pages[(b[p]>>2)&7])<<3)+int(b[p]&3)<<1+int((b[p+1]>>5)&1)]&(1<<(b[p+1]&0x1F)) != 0
}

func utf8Naming3(pages []uint8, b []byte, p int) bool {
	return namingBitmap[(int(pages[int(b[p]&0xF)<<4+int((b[p+1]>>2)&0xF)])<<3)+int(b[p+1]&3)<<1+int((b[p+2]>>5)&1)]&(1<<(b[p+2]&0x1F)) != 0
}

func utf8Invalid2(b []byte, p int) bool {
	return b[p] < 0xC2 || b[p+1]&0x80 == 0 || b[p+1]&0xC0 == 0xC0
}

func utf8Invalid3(b []byte, p int) bool {
	if b[p+2]&0x80 == 0 {
		return true
	}
	if b[p] == 0xEF && b[p+1] == 0xBF {
		if b[p+2] > 0xBD {
			return true
		}
	} else if b[p+2]&0xC0 == 0xC0 {
		return true
	}
	if b[p] == 0xE0 {
		return b[p+1] < 0xA0 || b[p+1]&0xC0 == 0xC0
	}
	if b[p+1]&0x80 == 0 {
		return true
	}
	if b[p] == 0xED {
		return b[p+1] > 0x9F
	}
	return b[p+1]&0xC0 == 0xC0
}

func utf8Invalid4(b []byte, p int) bool {
	if b[p+3]&0x80 == 0 || b[p+3]&0xC0 == 0xC0 || b[p+2]&0x80 == 0 || b[p+2]&0xC0 == 0xC0 {
		return true
	}
	if b[p] == 0xF0 {
		return b[p+1] < 0x90 || b[p+1]&0xC0 == 0xC0
	}
	if b[p+1]&0x80 == 0 {
		return true
	}
	if b[p] == 0xF4 {
		return b[p+1] > 0x8F
	}
	return b[p+1]&0xC0 == 0xC0
}

func unicodeByteType(hi, lo byte) int {
	switch hi {
	case 0xD8, 0xD9, 0xDA, 0xDB:
		return btLead4
	case 0xDC, 0xDD, 0xDE, 0xDF:
		return btTrail
	case 0xFF:
		switch lo {
		case 0xFF, 0xFE:
			return btNonxml
		}
	}
	return btNonascii
}

// BYTE_TYPE, BYTE_TO_ASCII, CHAR_MATCHES and the naming checks of the three instantiations.

func (e *encoding) byteType(b []byte, p int) int {
	switch e.kind {
	case kindLittle2:
		if b[p+1] == 0 {
			return int(e.typ[b[p]])
		}
		return unicodeByteType(b[p+1], b[p])
	case kindBig2:
		if b[p] == 0 {
			return int(e.typ[b[p+1]])
		}
		return unicodeByteType(b[p], b[p+1])
	}
	return int(e.typ[b[p]])
}

func (e *encoding) byteToASCII(b []byte, p int) int {
	switch e.kind {
	case kindLittle2:
		if b[p+1] == 0 {
			return int(b[p])
		}
		return -1
	case kindBig2:
		if b[p] == 0 {
			return int(b[p+1])
		}
		return -1
	}
	return int(int8(b[p]))
}

func (e *encoding) charMatches(b []byte, p int, c byte) bool {
	switch e.kind {
	case kindLittle2:
		return b[p+1] == 0 && b[p] == c
	case kindBig2:
		return b[p] == 0 && b[p+1] == c
	}
	return b[p] == c
}

func (e *encoding) isNameChar(b []byte, p, n int) bool {
	switch e.multi {
	case multiUTF8:
		switch n {
		case 2:
			return utf8Naming2(namePages[:], b, p)
		case 3:
			return utf8Naming3(namePages[:], b, p)
		}
		return false
	case multiUnknown:
		return e.unk.isName(b, p)
	}
	return false
}

func (e *encoding) isNmstrtChar(b []byte, p, n int) bool {
	switch e.multi {
	case multiUTF8:
		switch n {
		case 2:
			return utf8Naming2(nmstrtPages[:], b, p)
		case 3:
			return utf8Naming3(nmstrtPages[:], b, p)
		}
		return false
	case multiUnknown:
		return e.unk.isNmstrt(b, p)
	}
	return false
}

func (e *encoding) isInvalidChar(b []byte, p, n int) bool {
	switch e.multi {
	case multiUTF8:
		switch n {
		case 2:
			return utf8Invalid2(b, p)
		case 3:
			return utf8Invalid3(b, p)
		}
		return utf8Invalid4(b, p)
	case multiUnknown:
		return e.unk.isInvalid(b, p)
	}
	return false
}

func (e *encoding) isNameCharMinBPC(b []byte, p int) bool {
	switch e.kind {
	case kindLittle2:
		return ucs2Naming(namePages[:], b[p+1], b[p])
	case kindBig2:
		return ucs2Naming(namePages[:], b[p], b[p+1])
	}
	return false
}

func (e *encoding) isNmstrtCharMinBPC(b []byte, p int) bool {
	switch e.kind {
	case kindLittle2:
		return ucs2Naming(nmstrtPages[:], b[p+1], b[p])
	case kindBig2:
		return ucs2Naming(nmstrtPages[:], b[p], b[p+1])
	}
	return false
}

func (e *encoding) hasChars(ptr, end, count int) bool { return end-ptr >= count*e.minBPC }
func (e *encoding) hasChar(ptr, end int) bool         { return end-ptr >= e.minBPC }

// The macro cases: each steps over one character of byte type bt at ptr, or reports why not.
const (
	stepOK = iota
	stepNo // bt is not in the case set: the caller's other cases apply
	stepInvalid
	stepPartialChar
)

// invalidStep is INVALID_CASES.
func (e *encoding) invalidStep(b []byte, ptr, end, bt int) (int, int) {
	switch bt {
	case btLead2, btLead3, btLead4:
		n := leadN(bt)
		if end-ptr < n {
			return ptr, stepPartialChar
		}
		if e.isInvalidChar(b, ptr, n) {
			return ptr, stepInvalid
		}
		return ptr + n, stepOK
	case btNonxml, btMalform, btTrail:
		return ptr, stepInvalid
	}
	return ptr, stepNo
}

// nameStep is CHECK_NAME_CASES, nmstrtStep CHECK_NMSTRT_CASES.
func (e *encoding) nameStep(b []byte, ptr, end, bt int) (int, int) {
	switch bt {
	case btNonascii:
		if !e.isNameCharMinBPC(b, ptr) {
			return ptr, stepInvalid
		}
		return ptr + e.minBPC, stepOK
	case btNmstrt, btHex, btDigit, btName, btMinus:
		return ptr + e.minBPC, stepOK
	case btLead2, btLead3, btLead4:
		n := leadN(bt)
		if end-ptr < n {
			return ptr, stepPartialChar
		}
		if e.isInvalidChar(b, ptr, n) || !e.isNameChar(b, ptr, n) {
			return ptr, stepInvalid
		}
		return ptr + n, stepOK
	}
	return ptr, stepNo
}

func (e *encoding) nmstrtStep(b []byte, ptr, end, bt int) (int, int) {
	switch bt {
	case btNonascii:
		if !e.isNmstrtCharMinBPC(b, ptr) {
			return ptr, stepInvalid
		}
		return ptr + e.minBPC, stepOK
	case btNmstrt, btHex:
		return ptr + e.minBPC, stepOK
	case btLead2, btLead3, btLead4:
		n := leadN(bt)
		if end-ptr < n {
			return ptr, stepPartialChar
		}
		if e.isInvalidChar(b, ptr, n) || !e.isNmstrtChar(b, ptr, n) {
			return ptr, stepInvalid
		}
		return ptr + n, stepOK
	}
	return ptr, stepNo
}

// stepTok turns a failed step into the scanner's return: the token and *nextTokPtr.
func stepTok(np, st int) (int, int) {
	if st == stepPartialChar {
		return tokPartialChar, np
	}
	return tokInvalid, np
}

// scanComment: ptr points to the character following "<!-".
func (e *encoding) scanComment(b []byte, ptr, end int) (int, int) {
	if e.hasChar(ptr, end) {
		if !e.charMatches(b, ptr, '-') {
			return tokInvalid, ptr
		}
		ptr += e.minBPC
		for e.hasChar(ptr, end) {
			bt := e.byteType(b, ptr)
			if np, st := e.invalidStep(b, ptr, end, bt); st != stepNo {
				if st != stepOK {
					return stepTok(np, st)
				}
				ptr = np
				continue
			}
			if bt == btMinus {
				ptr += e.minBPC
				if !e.hasChar(ptr, end) {
					return tokPartial, ptr
				}
				if e.charMatches(b, ptr, '-') {
					ptr += e.minBPC
					if !e.hasChar(ptr, end) {
						return tokPartial, ptr
					}
					if !e.charMatches(b, ptr, '>') {
						return tokInvalid, ptr
					}
					return tokComment, ptr + e.minBPC
				}
				continue
			}
			ptr += e.minBPC
		}
	}
	return tokPartial, ptr
}

// scanDecl: ptr points to the character following "<!".
func (e *encoding) scanDecl(b []byte, ptr, end int) (int, int) {
	if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	switch e.byteType(b, ptr) {
	case btMinus:
		return e.scanComment(b, ptr+e.minBPC, end)
	case btLsqb:
		return tokCondSectOpen, ptr + e.minBPC
	case btNmstrt, btHex:
		ptr += e.minBPC
	default:
		return tokInvalid, ptr
	}
	for e.hasChar(ptr, end) {
		switch e.byteType(b, ptr) {
		case btPercnt:
			if !e.hasChars(ptr, end, 2) {
				return tokPartial, ptr
			}
			switch e.byteType(b, ptr+e.minBPC) {
			case btS, btCr, btLf, btPercnt:
				return tokInvalid, ptr
			}
			return tokDeclOpen, ptr
		case btS, btCr, btLf:
			return tokDeclOpen, ptr
		case btNmstrt, btHex:
			ptr += e.minBPC
		default:
			return tokInvalid, ptr
		}
	}
	return tokPartial, ptr
}

// checkPiTarget reports whether the target ptr..end may name a PI (an "xml" in another case may
// not), and whether it is the XML declaration.
func (e *encoding) checkPiTarget(b []byte, ptr, end int) (bool, int) {
	upper := false
	tok := tokPI
	if end-ptr != e.minBPC*3 {
		return true, tok
	}
	switch e.byteToASCII(b, ptr) {
	case 'x':
	case 'X':
		upper = true
	default:
		return true, tok
	}
	ptr += e.minBPC
	switch e.byteToASCII(b, ptr) {
	case 'm':
	case 'M':
		upper = true
	default:
		return true, tok
	}
	ptr += e.minBPC
	switch e.byteToASCII(b, ptr) {
	case 'l':
	case 'L':
		upper = true
	default:
		return true, tok
	}
	if upper {
		return false, tok
	}
	return true, tokXMLDecl
}

// scanPi: ptr points to the character following "<?".
func (e *encoding) scanPi(b []byte, ptr, end int) (int, int) {
	target := ptr
	if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	np, st := e.nmstrtStep(b, ptr, end, e.byteType(b, ptr))
	switch st {
	case stepOK:
		ptr = np
	case stepNo:
		return tokInvalid, ptr
	default:
		return stepTok(np, st)
	}
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.nameStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		switch bt {
		case btS, btCr, btLf:
			ok, tok := e.checkPiTarget(b, target, ptr)
			if !ok {
				return tokInvalid, ptr
			}
			ptr += e.minBPC
			for e.hasChar(ptr, end) {
				bt := e.byteType(b, ptr)
				if np, st := e.invalidStep(b, ptr, end, bt); st != stepNo {
					if st != stepOK {
						return stepTok(np, st)
					}
					ptr = np
					continue
				}
				if bt == btQuest {
					ptr += e.minBPC
					if !e.hasChar(ptr, end) {
						return tokPartial, ptr
					}
					if e.charMatches(b, ptr, '>') {
						return tok, ptr + e.minBPC
					}
					continue
				}
				ptr += e.minBPC
			}
			return tokPartial, ptr
		case btQuest:
			ok, tok := e.checkPiTarget(b, target, ptr)
			if !ok {
				return tokInvalid, ptr
			}
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			if e.charMatches(b, ptr, '>') {
				return tok, ptr + e.minBPC
			}
			return tokInvalid, ptr
		default:
			return tokInvalid, ptr
		}
	}
	return tokPartial, ptr
}

func (e *encoding) scanCdataSection(b []byte, ptr, end int) (int, int) {
	const cdataLsqb = "CDATA["
	if !e.hasChars(ptr, end, 6) {
		return tokPartial, ptr
	}
	for i := 0; i < 6; i, ptr = i+1, ptr+e.minBPC {
		if !e.charMatches(b, ptr, cdataLsqb[i]) {
			return tokInvalid, ptr
		}
	}
	return tokCdataSectOpen, ptr
}

// evenEnd shrinks end to a whole number of characters; ok is false when not one remains.
func (e *encoding) evenEnd(ptr, end int) (int, bool) {
	if e.minBPC > 1 {
		n := end - ptr
		if n&(e.minBPC-1) != 0 {
			n &^= e.minBPC - 1
			if n == 0 {
				return end, false
			}
			end = ptr + n
		}
	}
	return end, true
}

func (e *encoding) cdataSectionTok(b []byte, ptr, end int) (int, int) {
	if ptr >= end {
		return tokNone, ptr
	}
	end, ok := e.evenEnd(ptr, end)
	if !ok {
		return tokPartial, ptr
	}
	bt := e.byteType(b, ptr)
	switch bt {
	case btRsqb:
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return tokPartial, ptr
		}
		if !e.charMatches(b, ptr, ']') {
			break
		}
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return tokPartial, ptr
		}
		if !e.charMatches(b, ptr, '>') {
			ptr -= e.minBPC
			break
		}
		return tokCdataSectClose, ptr + e.minBPC
	case btCr:
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return tokPartial, ptr
		}
		if e.byteType(b, ptr) == btLf {
			ptr += e.minBPC
		}
		return tokDataNewline, ptr
	case btLf:
		return tokDataNewline, ptr + e.minBPC
	default:
		if np, st := e.invalidStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
		} else {
			ptr += e.minBPC
		}
	}
	for e.hasChar(ptr, end) {
		switch bt := e.byteType(b, ptr); bt {
		case btLead2, btLead3, btLead4:
			n := leadN(bt)
			if end-ptr < n || e.isInvalidChar(b, ptr, n) {
				return tokDataChars, ptr
			}
			ptr += n
		case btNonxml, btMalform, btTrail, btCr, btLf, btRsqb:
			return tokDataChars, ptr
		default:
			ptr += e.minBPC
		}
	}
	return tokDataChars, ptr
}

// scanEndTag: ptr points to the character following "</".
func (e *encoding) scanEndTag(b []byte, ptr, end int) (int, int) {
	if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	np, st := e.nmstrtStep(b, ptr, end, e.byteType(b, ptr))
	switch st {
	case stepOK:
		ptr = np
	case stepNo:
		return tokInvalid, ptr
	default:
		return stepTok(np, st)
	}
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.nameStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		switch bt {
		case btS, btCr, btLf:
			for ptr += e.minBPC; e.hasChar(ptr, end); ptr += e.minBPC {
				switch e.byteType(b, ptr) {
				case btS, btCr, btLf:
				case btGt:
					return tokEndTag, ptr + e.minBPC
				default:
					return tokInvalid, ptr
				}
			}
			return tokPartial, ptr
		case btColon:
			// No need to check the qname syntax: the end tag must match the start tag exactly.
			ptr += e.minBPC
		case btGt:
			return tokEndTag, ptr + e.minBPC
		default:
			return tokInvalid, ptr
		}
	}
	return tokPartial, ptr
}

// scanHexCharRef: ptr points to the character following "&#X".
func (e *encoding) scanHexCharRef(b []byte, ptr, end int) (int, int) {
	if e.hasChar(ptr, end) {
		switch e.byteType(b, ptr) {
		case btDigit, btHex:
		default:
			return tokInvalid, ptr
		}
		for ptr += e.minBPC; e.hasChar(ptr, end); ptr += e.minBPC {
			switch e.byteType(b, ptr) {
			case btDigit, btHex:
			case btSemi:
				return tokCharRef, ptr + e.minBPC
			default:
				return tokInvalid, ptr
			}
		}
	}
	return tokPartial, ptr
}

// scanCharRef: ptr points to the character following "&#".
func (e *encoding) scanCharRef(b []byte, ptr, end int) (int, int) {
	if e.hasChar(ptr, end) {
		if e.charMatches(b, ptr, 'x') {
			return e.scanHexCharRef(b, ptr+e.minBPC, end)
		}
		if e.byteType(b, ptr) != btDigit {
			return tokInvalid, ptr
		}
		for ptr += e.minBPC; e.hasChar(ptr, end); ptr += e.minBPC {
			switch e.byteType(b, ptr) {
			case btDigit:
			case btSemi:
				return tokCharRef, ptr + e.minBPC
			default:
				return tokInvalid, ptr
			}
		}
	}
	return tokPartial, ptr
}

// scanRef: ptr points to the character following "&".
func (e *encoding) scanRef(b []byte, ptr, end int) (int, int) {
	if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	bt := e.byteType(b, ptr)
	np, st := e.nmstrtStep(b, ptr, end, bt)
	switch st {
	case stepOK:
		ptr = np
	case stepNo:
		if bt == btNum {
			return e.scanCharRef(b, ptr+e.minBPC, end)
		}
		return tokInvalid, ptr
	default:
		return stepTok(np, st)
	}
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.nameStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		if bt == btSemi {
			return tokEntityRef, ptr + e.minBPC
		}
		return tokInvalid, ptr
	}
	return tokPartial, ptr
}

// scanAtts: ptr points to the character following the first character of an attribute name.
func (e *encoding) scanAtts(b []byte, ptr, end int) (int, int) {
	hadColon := false
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.nameStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		switch bt {
		case btColon:
			if hadColon {
				return tokInvalid, ptr
			}
			hadColon = true
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			np, st := e.nmstrtStep(b, ptr, end, e.byteType(b, ptr))
			switch st {
			case stepOK:
				ptr = np
			case stepNo:
				return tokInvalid, ptr
			default:
				return stepTok(np, st)
			}
			continue
		case btS, btCr, btLf:
			for {
				ptr += e.minBPC
				if !e.hasChar(ptr, end) {
					return tokPartial, ptr
				}
				t := e.byteType(b, ptr)
				if t == btEquals {
					break
				}
				switch t {
				case btS, btLf, btCr:
				default:
					return tokInvalid, ptr
				}
			}
		case btEquals:
		default:
			return tokInvalid, ptr
		}
		// BT_EQUALS
		hadColon = false
		var open int
		for {
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			open = e.byteType(b, ptr)
			if open == btQuot || open == btApos {
				break
			}
			switch open {
			case btS, btLf, btCr:
			default:
				return tokInvalid, ptr
			}
		}
		ptr += e.minBPC
		// in attribute value
		for {
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			t := e.byteType(b, ptr)
			if t == open {
				break
			}
			if np, st := e.invalidStep(b, ptr, end, t); st != stepNo {
				if st != stepOK {
					return stepTok(np, st)
				}
				ptr = np
				continue
			}
			switch t {
			case btAmp:
				tok, np := e.scanRef(b, ptr+e.minBPC, end)
				if tok <= 0 {
					return tok, np
				}
				ptr = np
			case btLt:
				return tokInvalid, ptr
			default:
				ptr += e.minBPC
			}
		}
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return tokPartial, ptr
		}
		switch e.byteType(b, ptr) {
		case btS, btCr, btLf:
		case btSol:
			return e.tagSol(b, ptr, end, tokEmptyElementWithAtts)
		case btGt:
			return tokStartTagWithAtts, ptr + e.minBPC
		default:
			return tokInvalid, ptr
		}
		// ptr points to the closing quote
	next:
		for {
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			bt := e.byteType(b, ptr)
			np, st := e.nmstrtStep(b, ptr, end, bt)
			switch st {
			case stepOK:
				ptr = np
				break next
			case stepInvalid, stepPartialChar:
				return stepTok(np, st)
			}
			switch bt {
			case btS, btCr, btLf:
				continue
			case btGt:
				return tokStartTagWithAtts, ptr + e.minBPC
			case btSol:
				return e.tagSol(b, ptr, end, tokEmptyElementWithAtts)
			default:
				return tokInvalid, ptr
			}
		}
	}
	return tokPartial, ptr
}

// tagSol is the `sol:` label of scanAtts and scanLt: ptr points to the "/" of "/>".
func (e *encoding) tagSol(b []byte, ptr, end, tok int) (int, int) {
	ptr += e.minBPC
	if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	if !e.charMatches(b, ptr, '>') {
		return tokInvalid, ptr
	}
	return tok, ptr + e.minBPC
}

// scanLt: ptr points to the character following "<".
func (e *encoding) scanLt(b []byte, ptr, end int) (int, int) {
	if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	bt := e.byteType(b, ptr)
	np, st := e.nmstrtStep(b, ptr, end, bt)
	switch st {
	case stepOK:
		ptr = np
	case stepNo:
		switch bt {
		case btExcl:
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			switch e.byteType(b, ptr) {
			case btMinus:
				return e.scanComment(b, ptr+e.minBPC, end)
			case btLsqb:
				return e.scanCdataSection(b, ptr+e.minBPC, end)
			}
			return tokInvalid, ptr
		case btQuest:
			return e.scanPi(b, ptr+e.minBPC, end)
		case btSol:
			return e.scanEndTag(b, ptr+e.minBPC, end)
		}
		return tokInvalid, ptr
	default:
		return stepTok(np, st)
	}
	hadColon := false
	// we have a start-tag
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.nameStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		switch bt {
		case btColon:
			if hadColon {
				return tokInvalid, ptr
			}
			hadColon = true
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			np, st := e.nmstrtStep(b, ptr, end, e.byteType(b, ptr))
			switch st {
			case stepOK:
				ptr = np
			case stepNo:
				return tokInvalid, ptr
			default:
				return stepTok(np, st)
			}
		case btS, btCr, btLf:
			ptr += e.minBPC
			for e.hasChar(ptr, end) {
				bt := e.byteType(b, ptr)
				np, st := e.nmstrtStep(b, ptr, end, bt)
				switch st {
				case stepOK:
					return e.scanAtts(b, np, end)
				case stepInvalid, stepPartialChar:
					return stepTok(np, st)
				}
				switch bt {
				case btGt:
					return tokStartTagNoAtts, ptr + e.minBPC
				case btSol:
					return e.tagSol(b, ptr, end, tokEmptyElementNoAtts)
				case btS, btCr, btLf:
					ptr += e.minBPC
					continue
				default:
					return tokInvalid, ptr
				}
			}
			return tokPartial, ptr
		case btGt:
			return tokStartTagNoAtts, ptr + e.minBPC
		case btSol:
			return e.tagSol(b, ptr, end, tokEmptyElementNoAtts)
		default:
			return tokInvalid, ptr
		}
	}
	return tokPartial, ptr
}

func (e *encoding) contentTok(b []byte, ptr, end int) (int, int) {
	if ptr >= end {
		return tokNone, ptr
	}
	end, ok := e.evenEnd(ptr, end)
	if !ok {
		return tokPartial, ptr
	}
	bt := e.byteType(b, ptr)
	switch bt {
	case btLt:
		return e.scanLt(b, ptr+e.minBPC, end)
	case btAmp:
		return e.scanRef(b, ptr+e.minBPC, end)
	case btCr:
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return tokTrailingCR, ptr
		}
		if e.byteType(b, ptr) == btLf {
			ptr += e.minBPC
		}
		return tokDataNewline, ptr
	case btLf:
		return tokDataNewline, ptr + e.minBPC
	case btRsqb:
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return tokTrailingRsqb, ptr
		}
		if !e.charMatches(b, ptr, ']') {
			break
		}
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return tokTrailingRsqb, ptr
		}
		if !e.charMatches(b, ptr, '>') {
			ptr -= e.minBPC
			break
		}
		return tokInvalid, ptr
	default:
		if np, st := e.invalidStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
		} else {
			ptr += e.minBPC
		}
	}
	for e.hasChar(ptr, end) {
		switch bt := e.byteType(b, ptr); bt {
		case btLead2, btLead3, btLead4:
			n := leadN(bt)
			if end-ptr < n || e.isInvalidChar(b, ptr, n) {
				return tokDataChars, ptr
			}
			ptr += n
		case btRsqb:
			if e.hasChars(ptr, end, 2) {
				if !e.charMatches(b, ptr+e.minBPC, ']') {
					ptr += e.minBPC
					continue
				}
				if e.hasChars(ptr, end, 3) {
					if !e.charMatches(b, ptr+2*e.minBPC, '>') {
						ptr += e.minBPC
						continue
					}
					return tokInvalid, ptr + 2*e.minBPC
				}
			}
			return tokDataChars, ptr
		case btAmp, btLt, btNonxml, btMalform, btTrail, btCr, btLf:
			return tokDataChars, ptr
		default:
			ptr += e.minBPC
		}
	}
	return tokDataChars, ptr
}

// scanPercent: ptr points to the character following "%".
func (e *encoding) scanPercent(b []byte, ptr, end int) (int, int) {
	if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	bt := e.byteType(b, ptr)
	np, st := e.nmstrtStep(b, ptr, end, bt)
	switch st {
	case stepOK:
		ptr = np
	case stepNo:
		switch bt {
		case btS, btLf, btCr, btPercnt:
			return tokPercent, ptr
		}
		return tokInvalid, ptr
	default:
		return stepTok(np, st)
	}
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.nameStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		if bt == btSemi {
			return tokParamEntityRef, ptr + e.minBPC
		}
		return tokInvalid, ptr
	}
	return tokPartial, ptr
}

func (e *encoding) scanPoundName(b []byte, ptr, end int) (int, int) {
	if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	np, st := e.nmstrtStep(b, ptr, end, e.byteType(b, ptr))
	switch st {
	case stepOK:
		ptr = np
	case stepNo:
		return tokInvalid, ptr
	default:
		return stepTok(np, st)
	}
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.nameStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		switch bt {
		case btCr, btLf, btS, btRpar, btGt, btPercnt, btVerbar:
			return tokPoundName, ptr
		}
		return tokInvalid, ptr
	}
	return -tokPoundName, ptr
}

func (e *encoding) scanLit(open int, b []byte, ptr, end int) (int, int) {
	for e.hasChar(ptr, end) {
		t := e.byteType(b, ptr)
		if np, st := e.invalidStep(b, ptr, end, t); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		switch t {
		case btQuot, btApos:
			ptr += e.minBPC
			if t != open {
				continue
			}
			if !e.hasChar(ptr, end) {
				return -tokLiteral, ptr
			}
			switch e.byteType(b, ptr) {
			case btS, btCr, btLf, btGt, btPercnt, btLsqb:
				return tokLiteral, ptr
			}
			return tokInvalid, ptr
		default:
			ptr += e.minBPC
		}
	}
	return tokPartial, ptr
}

func (e *encoding) prologTok(b []byte, ptr, end int) (int, int) {
	if ptr >= end {
		return tokNone, ptr
	}
	end, ok := e.evenEnd(ptr, end)
	if !ok {
		return tokPartial, ptr
	}
	var tok int
	bt := e.byteType(b, ptr)
	switch bt {
	case btQuot:
		return e.scanLit(btQuot, b, ptr+e.minBPC, end)
	case btApos:
		return e.scanLit(btApos, b, ptr+e.minBPC, end)
	case btLt:
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return tokPartial, ptr
		}
		switch e.byteType(b, ptr) {
		case btExcl:
			return e.scanDecl(b, ptr+e.minBPC, end)
		case btQuest:
			return e.scanPi(b, ptr+e.minBPC, end)
		case btNmstrt, btHex, btNonascii, btLead2, btLead3, btLead4:
			return tokInstanceStart, ptr - e.minBPC
		}
		return tokInvalid, ptr
	case btCr, btS, btLf:
		if bt == btCr && ptr+e.minBPC == end {
			// This might be part of a CR/LF pair.
			return -tokPrologS, end
		}
		for {
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				break
			}
			switch e.byteType(b, ptr) {
			case btS, btLf:
				continue
			case btCr:
				// don't split a CR/LF pair
				if ptr+e.minBPC != end {
					continue
				}
			}
			return tokPrologS, ptr
		}
		return tokPrologS, ptr
	case btPercnt:
		return e.scanPercent(b, ptr+e.minBPC, end)
	case btComma:
		return tokComma, ptr + e.minBPC
	case btLsqb:
		return tokOpenBracket, ptr + e.minBPC
	case btRsqb:
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return -tokCloseBracket, ptr
		}
		if e.charMatches(b, ptr, ']') {
			if !e.hasChars(ptr, end, 2) {
				return tokPartial, ptr
			}
			if e.charMatches(b, ptr+e.minBPC, '>') {
				return tokCondSectClose, ptr + 2*e.minBPC
			}
		}
		return tokCloseBracket, ptr
	case btLpar:
		return tokOpenParen, ptr + e.minBPC
	case btRpar:
		ptr += e.minBPC
		if !e.hasChar(ptr, end) {
			return -tokCloseParen, ptr
		}
		switch e.byteType(b, ptr) {
		case btAst:
			return tokCloseParenAsterisk, ptr + e.minBPC
		case btQuest:
			return tokCloseParenQuestion, ptr + e.minBPC
		case btPlus:
			return tokCloseParenPlus, ptr + e.minBPC
		case btCr, btLf, btS, btGt, btComma, btVerbar, btRpar:
			return tokCloseParen, ptr
		}
		return tokInvalid, ptr
	case btVerbar:
		return tokOr, ptr + e.minBPC
	case btGt:
		return tokDeclClose, ptr + e.minBPC
	case btNum:
		return e.scanPoundName(b, ptr+e.minBPC, end)
	case btLead2, btLead3, btLead4:
		n := leadN(bt)
		if end-ptr < n {
			return tokPartialChar, ptr
		}
		if e.isInvalidChar(b, ptr, n) {
			return tokInvalid, ptr
		}
		if e.isNmstrtChar(b, ptr, n) {
			ptr += n
			tok = tokName
			break
		}
		if e.isNameChar(b, ptr, n) {
			ptr += n
			tok = tokNmtoken
			break
		}
		return tokInvalid, ptr
	case btNmstrt, btHex:
		tok = tokName
		ptr += e.minBPC
	case btDigit, btName, btMinus, btColon:
		tok = tokNmtoken
		ptr += e.minBPC
	case btNonascii:
		if e.isNmstrtCharMinBPC(b, ptr) {
			ptr += e.minBPC
			tok = tokName
			break
		}
		if e.isNameCharMinBPC(b, ptr) {
			ptr += e.minBPC
			tok = tokNmtoken
			break
		}
		return tokInvalid, ptr
	default:
		return tokInvalid, ptr
	}
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.nameStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		switch bt {
		case btGt, btRpar, btComma, btVerbar, btLsqb, btPercnt, btS, btCr, btLf:
			return tok, ptr
		case btColon:
			ptr += e.minBPC
			switch tok {
			case tokName:
				if !e.hasChar(ptr, end) {
					return tokPartial, ptr
				}
				tok = tokPrefixedName
				np, st := e.nameStep(b, ptr, end, e.byteType(b, ptr))
				switch st {
				case stepOK:
					ptr = np
				case stepNo:
					tok = tokNmtoken
				default:
					return stepTok(np, st)
				}
			case tokPrefixedName:
				tok = tokNmtoken
			}
		case btPlus:
			if tok == tokNmtoken {
				return tokInvalid, ptr
			}
			return tokNamePlus, ptr + e.minBPC
		case btAst:
			if tok == tokNmtoken {
				return tokInvalid, ptr
			}
			return tokNameAsterisk, ptr + e.minBPC
		case btQuest:
			if tok == tokNmtoken {
				return tokInvalid, ptr
			}
			return tokNameQuestion, ptr + e.minBPC
		default:
			return tokInvalid, ptr
		}
	}
	return -tok, ptr
}

func (e *encoding) attributeValueTok(b []byte, ptr, end int) (int, int) {
	if ptr >= end {
		return tokNone, ptr
	} else if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	start := ptr
	for e.hasChar(ptr, end) {
		switch bt := e.byteType(b, ptr); bt {
		case btLead2, btLead3, btLead4:
			ptr += leadN(bt) // the encoding has already been validated
		case btAmp:
			if ptr == start {
				return e.scanRef(b, ptr+e.minBPC, end)
			}
			return tokDataChars, ptr
		case btLt:
			// this is for inside entity references
			return tokInvalid, ptr
		case btLf:
			if ptr == start {
				return tokDataNewline, ptr + e.minBPC
			}
			return tokDataChars, ptr
		case btCr:
			if ptr == start {
				ptr += e.minBPC
				if !e.hasChar(ptr, end) {
					return tokTrailingCR, ptr
				}
				if e.byteType(b, ptr) == btLf {
					ptr += e.minBPC
				}
				return tokDataNewline, ptr
			}
			return tokDataChars, ptr
		case btS:
			if ptr == start {
				return tokAttributeValueS, ptr + e.minBPC
			}
			return tokDataChars, ptr
		default:
			ptr += e.minBPC
		}
	}
	return tokDataChars, ptr
}

func (e *encoding) entityValueTok(b []byte, ptr, end int) (int, int) {
	if ptr >= end {
		return tokNone, ptr
	} else if !e.hasChar(ptr, end) {
		return tokPartial, ptr
	}
	start := ptr
	for e.hasChar(ptr, end) {
		switch bt := e.byteType(b, ptr); bt {
		case btLead2, btLead3, btLead4:
			ptr += leadN(bt)
		case btAmp:
			if ptr == start {
				return e.scanRef(b, ptr+e.minBPC, end)
			}
			return tokDataChars, ptr
		case btPercnt:
			if ptr == start {
				tok, np := e.scanPercent(b, ptr+e.minBPC, end)
				if tok == tokPercent {
					return tokInvalid, np
				}
				return tok, np
			}
			return tokDataChars, ptr
		case btLf:
			if ptr == start {
				return tokDataNewline, ptr + e.minBPC
			}
			return tokDataChars, ptr
		case btCr:
			if ptr == start {
				ptr += e.minBPC
				if !e.hasChar(ptr, end) {
					return tokTrailingCR, ptr
				}
				if e.byteType(b, ptr) == btLf {
					ptr += e.minBPC
				}
				return tokDataNewline, ptr
			}
			return tokDataChars, ptr
		default:
			ptr += e.minBPC
		}
	}
	return tokDataChars, ptr
}

func (e *encoding) ignoreSectionTok(b []byte, ptr, end int) (int, int) {
	level := 0
	if e.minBPC > 1 {
		n := end - ptr
		if n&(e.minBPC-1) != 0 {
			n &^= e.minBPC - 1
			end = ptr + n
		}
	}
	for e.hasChar(ptr, end) {
		bt := e.byteType(b, ptr)
		if np, st := e.invalidStep(b, ptr, end, bt); st != stepNo {
			if st != stepOK {
				return stepTok(np, st)
			}
			ptr = np
			continue
		}
		switch bt {
		case btLt:
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			if e.charMatches(b, ptr, '!') {
				ptr += e.minBPC
				if !e.hasChar(ptr, end) {
					return tokPartial, ptr
				}
				if e.charMatches(b, ptr, '[') {
					level++
					ptr += e.minBPC
				}
			}
		case btRsqb:
			ptr += e.minBPC
			if !e.hasChar(ptr, end) {
				return tokPartial, ptr
			}
			if e.charMatches(b, ptr, ']') {
				ptr += e.minBPC
				if !e.hasChar(ptr, end) {
					return tokPartial, ptr
				}
				if e.charMatches(b, ptr, '>') {
					ptr += e.minBPC
					if level == 0 {
						return tokIgnoreSect, ptr
					}
					level--
				}
			}
		default:
			ptr += e.minBPC
		}
	}
	return tokPartial, ptr
}

// isPublicId reports whether the literal ptr..end (quotes included) is a valid public id, and
// where it is not.
func (e *encoding) isPublicId(b []byte, ptr, end int) (bool, int) {
	ptr += e.minBPC
	end -= e.minBPC
	for ; e.hasChar(ptr, end); ptr += e.minBPC {
		switch e.byteType(b, ptr) {
		case btDigit, btHex, btMinus, btApos, btLpar, btRpar, btPlus, btComma, btSol, btEquals,
			btQuest, btCr, btLf, btSemi, btExcl, btAst, btPercnt, btNum, btColon:
			continue
		case btS:
			if e.charMatches(b, ptr, '\t') {
				return false, ptr
			}
			continue
		case btName, btNmstrt:
			if e.byteToASCII(b, ptr)&^0x7f == 0 {
				continue
			}
		}
		switch e.byteToASCII(b, ptr) {
		case '$', '@':
		default:
			return false, ptr
		}
	}
	return true, ptr
}

// getAtts must only be called for a well-formed start tag or empty element tag. It returns the
// number of attributes, storing the first len(atts) of them.
func (e *encoding) getAtts(b []byte, ptr int, atts []attribute) int {
	const (
		other = iota
		inName
		inValue
	)
	state := inName
	nAtts := 0
	open := 0
	startName := func() {
		if state == other {
			if nAtts < len(atts) {
				atts[nAtts].name = ptr
				atts[nAtts].normalized = true
			}
			state = inName
		}
	}
	for ptr += e.minBPC; ; ptr += e.minBPC {
		switch bt := e.byteType(b, ptr); bt {
		case btLead2, btLead3, btLead4:
			startName()
			ptr += leadN(bt) - e.minBPC
		case btNonascii, btNmstrt, btHex:
			startName()
		case btQuot, btApos:
			if state != inValue {
				if nAtts < len(atts) {
					atts[nAtts].valuePtr = ptr + e.minBPC
				}
				state = inValue
				open = bt
			} else if open == bt {
				state = other
				if nAtts < len(atts) {
					atts[nAtts].valueEnd = ptr
				}
				nAtts++
			}
		case btAmp:
			if nAtts < len(atts) {
				atts[nAtts].normalized = false
			}
		case btS:
			if state == inName {
				state = other
			} else if state == inValue && nAtts < len(atts) && atts[nAtts].normalized &&
				(ptr == atts[nAtts].valuePtr || e.byteToASCII(b, ptr) != ' ' ||
					e.byteToASCII(b, ptr+e.minBPC) == ' ' || e.byteType(b, ptr+e.minBPC) == open) {
				atts[nAtts].normalized = false
			}
		case btCr, btLf:
			// This case ensures that the first attribute name is counted. Apart from that we could
			// just change state on the quote.
			if state == inName {
				state = other
			} else if state == inValue && nAtts < len(atts) {
				atts[nAtts].normalized = false
			}
		case btGt, btSol:
			if state != inValue {
				return nAtts
			}
		}
	}
}

func (e *encoding) charRefNumber(b []byte, ptr int) int {
	result := 0
	// skip &#
	ptr += 2 * e.minBPC
	if e.charMatches(b, ptr, 'x') {
		for ptr += e.minBPC; !e.charMatches(b, ptr, ';'); ptr += e.minBPC {
			c := e.byteToASCII(b, ptr)
			switch {
			case c >= '0' && c <= '9':
				result <<= 4
				result |= c - '0'
			case c >= 'A' && c <= 'F':
				result <<= 4
				result += 10 + (c - 'A')
			case c >= 'a' && c <= 'f':
				result <<= 4
				result += 10 + (c - 'a')
			}
			if result >= 0x110000 {
				return -1
			}
		}
	} else {
		for ; !e.charMatches(b, ptr, ';'); ptr += e.minBPC {
			c := e.byteToASCII(b, ptr)
			result *= 10
			result += c - '0'
			if result >= 0x110000 {
				return -1
			}
		}
	}
	return checkCharRefNumber(result)
}

func (e *encoding) predefinedEntityName(b []byte, ptr, end int) int {
	switch (end - ptr) / e.minBPC {
	case 2:
		if e.charMatches(b, ptr+e.minBPC, 't') {
			switch e.byteToASCII(b, ptr) {
			case 'l':
				return '<'
			case 'g':
				return '>'
			}
		}
	case 3:
		if e.charMatches(b, ptr, 'a') {
			ptr += e.minBPC
			if e.charMatches(b, ptr, 'm') {
				ptr += e.minBPC
				if e.charMatches(b, ptr, 'p') {
					return '&'
				}
			}
		}
	case 4:
		switch e.byteToASCII(b, ptr) {
		case 'q':
			ptr += e.minBPC
			if e.charMatches(b, ptr, 'u') {
				ptr += e.minBPC
				if e.charMatches(b, ptr, 'o') {
					ptr += e.minBPC
					if e.charMatches(b, ptr, 't') {
						return '"'
					}
				}
			}
		case 'a':
			ptr += e.minBPC
			if e.charMatches(b, ptr, 'p') {
				ptr += e.minBPC
				if e.charMatches(b, ptr, 'o') {
					ptr += e.minBPC
					if e.charMatches(b, ptr, 's') {
						return '\''
					}
				}
			}
		}
	}
	return 0
}

func (e *encoding) nameMatchesASCII(b []byte, ptr1, end1 int, s string) bool {
	for i := 0; i < len(s); i, ptr1 = i+1, ptr1+e.minBPC {
		if end1-ptr1 < e.minBPC {
			return false
		}
		if !e.charMatches(b, ptr1, s[i]) {
			return false
		}
	}
	return ptr1 == end1
}

func (e *encoding) nameLength(b []byte, ptr int) int {
	start := ptr
	for {
		switch bt := e.byteType(b, ptr); bt {
		case btLead2, btLead3, btLead4:
			ptr += leadN(bt)
		case btNonascii, btNmstrt, btColon, btHex, btDigit, btName, btMinus:
			ptr += e.minBPC
		default:
			return ptr - start
		}
	}
}

func (e *encoding) skipS(b []byte, ptr int) int {
	for {
		switch e.byteType(b, ptr) {
		case btLf, btCr, btS:
			ptr += e.minBPC
		default:
			return ptr
		}
	}
}

func (e *encoding) updatePosition(b []byte, ptr, end int, pos *position) {
	if e.isInit {
		utf8Encoding.updatePosition(b, ptr, end, pos)
		return
	}
	for e.hasChar(ptr, end) {
		switch bt := e.byteType(b, ptr); bt {
		case btLead2, btLead3, btLead4:
			ptr += leadN(bt)
			pos.columnNumber++
		case btLf:
			pos.columnNumber = 0
			pos.lineNumber++
			ptr += e.minBPC
		case btCr:
			pos.lineNumber++
			ptr += e.minBPC
			if e.hasChar(ptr, end) && e.byteType(b, ptr) == btLf {
				ptr += e.minBPC
			}
			pos.columnNumber = 0
		default:
			ptr += e.minBPC
			pos.columnNumber++
		}
	}
}

// tok is XmlTok: the scanner for state.
func (e *encoding) tok(state int, b []byte, ptr, end int) (int, int) {
	if e.isInit {
		return e.initScan(state, b, ptr, end)
	}
	switch state {
	case prologState:
		return e.prologTok(b, ptr, end)
	case contentState:
		return e.contentTok(b, ptr, end)
	case cdataSectionState:
		return e.cdataSectionTok(b, ptr, end)
	}
	return e.ignoreSectionTok(b, ptr, end)
}

func (e *encoding) literalTok(literalType int, b []byte, ptr, end int) (int, int) {
	if literalType == attributeValueLiteral {
		return e.attributeValueTok(b, ptr, end)
	}
	return e.entityValueTok(b, ptr, end)
}

func checkCharRefNumber(result int) int {
	switch result >> 8 {
	case 0xD8, 0xD9, 0xDA, 0xDB, 0xDC, 0xDD, 0xDE, 0xDF:
		return -1
	case 0:
		if latin1Encoding.typ[result] == btNonxml {
			return -1
		}
	case 0xFF:
		if result == 0xFFFE || result == 0xFFFF {
			return -1
		}
	}
	return result
}

// utf8Encode is XmlUtf8Encode: c's UTF-8 bytes in buf, and how many.
func utf8Encode(c int, buf []byte) int {
	switch {
	case c < 0:
		return 0
	case c < 0x80:
		buf[0] = byte(c)
		return 1
	case c < 0x800:
		buf[0] = byte(c>>6 | 0xc0)
		buf[1] = byte(c&0x3f | 0x80)
		return 2
	case c < 0x10000:
		buf[0] = byte(c>>12 | 0xe0)
		buf[1] = byte(c>>6&0x3f | 0x80)
		buf[2] = byte(c&0x3f | 0x80)
		return 3
	case c < 0x110000:
		buf[0] = byte(c>>18 | 0xf0)
		buf[1] = byte(c>>12&0x3f | 0x80)
		buf[2] = byte(c>>6&0x3f | 0x80)
		buf[3] = byte(c&0x3f | 0x80)
		return 4
	}
	return 0
}
