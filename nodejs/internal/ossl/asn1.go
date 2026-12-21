// Package ossl reads the PEM and DER formats node reads through OpenSSL as OpenSSL 3.0 reads them.
// A failure is the errors OpenSSL raises for it.
package ossl

import (
	"math"
	"math/big"
	"slices"
)

func asn1Fail(reason string) error { return &Error{Lib: LibASN1, Reason: reason} }

// nested is err and ERR_R_NESTED_ASN1_ERROR, which a decoder raises after a part of what it decodes
// failed.
func nested(err error) error { return raise(err, LibASN1, "nested asn1 error") }

// badHeader is err and ASN1_R_BAD_OBJECT_HEADER, which asn1_check_tlen raises after
// ASN1_get_object failed.
func badHeader(err error) error { return raise(err, LibASN1, "bad object header") }

// The universal tags the templates name, and V_ASN1_OTHER, an ANY of another class.
const (
	tagBoolean     = 1
	tagInteger     = 2
	tagBitString   = 3
	tagOctetString = 4
	tagNull        = 5
	tagOID         = 6
	tagEnumerated  = 10
	tagUTF8String  = 12
	tagSequence    = 16
	tagSet         = 17
	tagIA5String   = 22
	tagUniversal   = 28
	tagBMPString   = 30
	tagOther       = -3

	classUniversal = 0x00
	classContext   = 0x80

	maxConstructedNest = 30
	maxStringNest      = 5
)

// A Value is what the decoder read for an item.
type Value struct {
	// DER is the item's encoding, its header included.
	DER []byte
	// Bytes is a primitive's content, the parts of a constructed string joined.
	Bytes []byte
	// Tag is a primitive's universal tag (an ANY's own), or tagOther.
	Tag int
	// Fields are a SEQUENCE's fields in template order, nil for an absent OPTIONAL one.
	Fields []*Value
	// Items are a SEQUENCE OF's or SET OF's elements.
	Items []*Value
	// Choice is a CHOICE's alternative, whose value is Fields[0].
	Choice int
}

type kind uint8

const (
	kindSeq kind = iota
	kindSeqOf
	kindSetOf
	kindPrim   // a universal primitive type, or a SEQUENCE or SET kept encoded
	kindBignum // OpenSSL's BIGNUM: an INTEGER whose content is not checked
	kindInt32  // OpenSSL's INT32: an INTEGER that fits a signed 32 bits
	kindAny
	kindChoice
	kindMString  // a universal primitive of one of the types mask has (ASN1_ITYPE_MSTRING)
	kindTemplate // an item that is one template, fields[0] (an item template, ASN1_ITEM_TEMPLATE)
)

// An Item is an ASN.1 type as OpenSSL's templates (ASN1_ITEM) describe it.
type Item struct {
	kind   kind
	utype  int
	mask   uint32
	fields []Field
	elem   *Item
}

// A Field is one of a SEQUENCE's templates (ASN1_TEMPLATE).
type Field struct {
	Item     *Item
	Optional bool
	Explicit int // the context tag of [n] EXPLICIT, or -1
	Implicit int // the context tag of [n] IMPLICIT, or -1
	// ADB picks the field from the fields before it (ASN1_ADB).
	ADB func(fields []*Value) Field
}

func prim(utype int) *Item           { return &Item{kind: kindPrim, utype: utype} }
func seqOf(elem *Item) *Item         { return &Item{kind: kindSeqOf, elem: elem} }
func setOf(elem *Item) *Item         { return &Item{kind: kindSetOf, elem: elem} }
func seq(fields ...Field) *Item      { return &Item{kind: kindSeq, fields: fields} }
func field(it *Item) Field           { return Field{Item: it, Explicit: -1, Implicit: -1} }
func optional(it *Item) Field        { f := field(it); f.Optional = true; return f }
func explicit(n int, it *Item) Field { f := field(it); f.Explicit = n; return f }
func implicit(n int, it *Item) Field { f := field(it); f.Implicit = n; return f }
func choice(alts ...Field) *Item     { return &Item{kind: kindChoice, fields: alts} }
func mstring(mask uint32) *Item      { return &Item{kind: kindMString, mask: mask} }
func itemTemplate(f Field) *Item     { return &Item{kind: kindTemplate, fields: []Field{f}} }

// The string types' bits (B_ASN1_*), which an MSTRING's mask has.
const (
	bNumericString   = 0x0001
	bPrintableString = 0x0002
	bT61String       = 0x0004
	bVideotexString  = 0x0008
	bIA5String       = 0x0010
	bGraphicString   = 0x0020
	bISO64String     = 0x0040
	bGeneralString   = 0x0080
	bUniversalString = 0x0100
	bOctetString     = 0x0200
	bBitString       = 0x0400
	bBMPString       = 0x0800
	bUnknown         = 0x1000
	bUTF8String      = 0x2000
	bUTCTime         = 0x4000
	bGeneralizedTime = 0x8000
	bSequence        = 0x10000

	bTime      = bUTCTime | bGeneralizedTime
	bPrintable = bNumericString | bPrintableString | bT61String | bIA5String | bBitString |
		bUniversalString | bBMPString | bUTF8String | bSequence | bUnknown
)

// tag2bit is ASN1_tag2bit's table: the bit of each universal tag.
var tag2bit = [31]uint32{
	0, 0, 0, bBitString, bOctetString, 0, 0, bUnknown,
	bUnknown, bUnknown, 0, bUnknown, bUTF8String, bUnknown, bUnknown, bUnknown,
	bSequence, 0, bNumericString, bPrintableString, bT61String, bVideotexString, bIA5String, bUTCTime,
	bGeneralizedTime, bGraphicString, bISO64String, bGeneralString, bUniversalString, bUnknown, bBMPString,
}

func isEOC(b []byte) bool { return len(b) >= 2 && b[0] == 0 && b[1] == 0 }

type header struct {
	tag     int
	class   byte
	cst     bool
	inf     bool
	hlen    int
	length  int
	tooLong bool // the length runs past the data, which ASN1_get_object flags with ASN1_R_TOO_LONG
}

func errHeaderTooLong() error { return asn1Fail("header too long") }

// getObject is ASN1_get_object reading the header at p, len(p) the data it may read.
func getObject(p []byte) (header, error) {
	var h header
	max := len(p)
	if max <= 0 {
		return h, asn1Fail("too small")
	}
	h.cst = p[0]&0x20 != 0
	h.class = p[0] & 0xc0
	i := 1
	if p[0]&0x1f == 0x1f {
		if max--; max == 0 {
			return h, errHeaderTooLong()
		}
		l := 0
		for p[i]&0x80 != 0 {
			l = l<<7 | int(p[i]&0x7f)
			i++
			if max--; max == 0 || l > math.MaxInt32>>7 {
				return h, errHeaderTooLong()
			}
		}
		h.tag = l<<7 | int(p[i]&0x7f)
		i++
	} else {
		h.tag = int(p[0] & 0x1f)
	}
	if max--; max == 0 {
		return h, errHeaderTooLong()
	}
	// asn1_get_length, which wants a byte past a long form's length octets.
	max--
	c := p[i]
	i++
	switch {
	case c == 0x80:
		h.inf = true
	case c&0x80 != 0:
		n := int(c & 0x7f)
		if max < n+1 {
			return h, errHeaderTooLong()
		}
		for n > 0 && p[i] == 0 {
			i++
			n--
		}
		if n > 8 {
			return h, errHeaderTooLong()
		}
		var l uint64
		for ; n > 0; n-- {
			l = l<<8 | uint64(p[i])
			i++
		}
		if l > math.MaxInt64 {
			return h, errHeaderTooLong()
		}
		h.length = int(l)
	default:
		h.length = int(c)
	}
	if h.inf && !h.cst {
		return h, errHeaderTooLong()
	}
	h.hlen = i
	h.tooLong = h.length > len(p)-i
	return h, nil
}

type tlen struct {
	header
	plen   int
	absent bool
}

// checkTLen is asn1_check_tlen: the header at in with the tag and class expected (any for a
// negative tag), absent when an optional item's tag does not match.
func checkTLen(in []byte, tag int, class byte, opt bool) (tlen, error) {
	if len(in) <= 0 {
		return tlen{}, asn1Fail("too small")
	}
	h, err := getObject(in)
	if err != nil {
		return tlen{}, badHeader(err)
	}
	if h.tooLong {
		return tlen{}, badHeader(asn1Fail("too long"))
	}
	if tag >= 0 && (tag != h.tag || class != h.class) {
		if opt {
			return tlen{absent: true}, nil
		}
		return tlen{}, asn1Fail("wrong tag")
	}
	t := tlen{header: h, plen: h.length}
	if h.inf {
		t.plen = len(in) - h.hlen
	}
	return t, nil
}

// readBIO is asn1_d2i_read_bio over a memory BIO of data, whose reads return eof when nothing is
// left: -1 for BIO_s_mem's, 0 for BIO_new_mem_buf's. It is the first object's encoding, an
// indefinite length one's end found by its end-of-contents octets.
func readBIO(data []byte, eof int) ([]byte, error) {
	der, _, err := readDER(data, eof)
	return der, err
}

// readBIO is asn1_d2i_read_bio on a thread whose error queue is q, under the mark it sets. It pops
// each "too long" a header it has not read all of raises to the newest mark, which takes its own mark
// and then its callers'. A failure clears the newest mark, and a success leaves its own.
func (q *Queue) readBIO(data []byte, eof int) []byte {
	der, tooLong, err := readDER(data, eof)
	q.SetMark()
	for range tooLong {
		q.Raise(Raised{LibASN1, "too long"})
		q.PopToMark()
	}
	if err != nil {
		q.raise(err)
		q.ClearLastMark()
		return nil
	}
	return der
}

// readDER is readBIO, with the number of headers it reads before all the content they announce.
func readDER(data []byte, eof int) (der []byte, tooLong int, err error) {
	const headerSize = 8
	want, eos, off, l := headerSize, 0, 0, 0
	read := func(n int) int {
		if l >= len(data) {
			return eof
		}
		n = min(n, len(data)-l)
		l += n
		return n
	}
	for {
		if diff := l - off; want >= diff {
			want -= diff
			if read(want) < 0 && diff == 0 {
				return nil, tooLong, asn1Fail("not enough data")
			}
		}
		if l == off {
			return nil, tooLong, &Error{Lib: LibASN1}
		}
		h, err := getObject(data[off:l])
		if err != nil {
			return nil, tooLong, err
		}
		if h.tooLong {
			tooLong++
		}
		off += h.hlen
		switch {
		case h.inf:
			eos++
			want = headerSize
		case eos > 0 && h.length == 0 && h.tag == 0:
			if eos--; eos == 0 {
				return data[:off], tooLong, nil
			}
			want = headerSize
		default:
			if need := h.length - (l - off); need > 0 {
				if need > math.MaxInt32 {
					return nil, tooLong, asn1Fail("too long")
				}
				if read(need) < need {
					return nil, tooLong, asn1Fail("not enough data")
				}
			}
			off += h.length
			if eos == 0 {
				return data[:off], tooLong, nil
			}
			want = headerSize
		}
	}
}

// Decode is ASN1_item_d2i: the item at the start of in.
func Decode(in []byte, it *Item) (*Value, error) {
	v, _, _, err := itemD2I(in, it, -1, 0, false, 0)
	return v, err
}

// itemD2I is asn1_item_embed_d2i: the item at the start of in, under an IMPLICIT tag (tag >= 0).
// It returns the bytes read, and absent for an optional item not there.
func itemD2I(in []byte, it *Item, tag int, class byte, opt bool, depth int) (*Value, int, bool, error) {
	if len(in) <= 0 {
		return nil, 0, false, asn1Fail("too small")
	}
	if depth++; depth > maxConstructedNest {
		return nil, 0, false, asn1Fail("nested too deep")
	}
	switch it.kind {
	case kindSeqOf, kindSetOf:
		return noExpD2I(in, field(it), false, depth)
	case kindSeq:
		return seqD2I(in, it, tag, class, opt, depth)
	case kindChoice:
		return choiceD2I(in, it, opt, depth)
	case kindMString:
		return mstringD2I(in, it, tag, opt)
	case kindTemplate:
		if tag >= 0 || opt {
			return nil, 0, false, asn1Fail("illegal options on item template")
		}
		return templateD2I(in, it.fields[0], false, depth)
	}
	return primD2I(in, it, tag, class, opt)
}

// mstringD2I is asn1_item_embed_d2i's MSTRING: the primitive of the universal type the data has,
// one of those it.mask has.
func mstringD2I(in []byte, it *Item, tag int, opt bool) (*Value, int, bool, error) {
	if tag >= 0 {
		return nil, 0, false, asn1Fail("bad template")
	}
	t, err := checkTLen(in, -1, 0, true)
	if err != nil {
		return nil, 0, false, nested(err)
	}
	if t.class != classUniversal {
		if opt {
			return nil, 0, true, nil
		}
		return nil, 0, false, asn1Fail("mstring not universal")
	}
	if t.tag >= len(tag2bit) || tag2bit[t.tag]&it.mask == 0 {
		if opt {
			return nil, 0, true, nil
		}
		return nil, 0, false, asn1Fail("mstring wrong tag")
	}
	return primD2I(in, prim(t.tag), -1, 0, false)
}

// choiceD2I is asn1_item_embed_d2i's CHOICE: the first alternative whose tag the data has.
func choiceD2I(in []byte, it *Item, opt bool, depth int) (*Value, int, bool, error) {
	for i, f := range it.fields {
		v, n, absent, err := templateD2I(in, f, true, depth)
		if err != nil {
			return nil, 0, false, nested(err)
		}
		if !absent {
			return &Value{DER: in[:n], Fields: []*Value{v}, Choice: i}, n, false, nil
		}
	}
	if opt {
		return nil, 0, true, nil
	}
	return nil, 0, false, asn1Fail("no matching choice type")
}

func seqD2I(in []byte, it *Item, tag int, class byte, opt bool, depth int) (*Value, int, bool, error) {
	if tag < 0 {
		tag, class = tagSequence, classUniversal
	}
	t, err := checkTLen(in, tag, class, opt)
	if err != nil {
		return nil, 0, false, nested(err)
	}
	if t.absent {
		return nil, 0, true, nil
	}
	if !t.cst {
		return nil, 0, false, asn1Fail("sequence not constructed")
	}
	p, l, eoc := t.hlen, t.plen, t.inf
	fields := make([]*Value, len(it.fields))
	i := 0
	for ; i < len(it.fields) && l > 0; i++ {
		f := it.fields[i]
		if f.ADB != nil {
			f = f.ADB(fields)
		}
		if isEOC(in[p : p+l]) {
			if !eoc {
				return nil, 0, false, asn1Fail("unexpected eoc")
			}
			p, l, eoc = p+2, l-2, false
			break
		}
		// The last field is not left out while data is left.
		v, n, absent, err := templateD2I(in[p:p+l], f, f.Optional && i != len(it.fields)-1, depth)
		if err != nil {
			return nil, 0, false, err
		}
		if absent {
			continue
		}
		fields[i] = v
		p, l = p+n, l-n
	}
	if eoc {
		if !isEOC(in[p : p+l]) {
			return nil, 0, false, asn1Fail("missing eoc")
		}
		p, l = p+2, l-2
	} else if !t.inf && l != 0 {
		return nil, 0, false, asn1Fail("sequence length mismatch")
	}
	for ; i < len(it.fields); i++ {
		f := it.fields[i]
		if f.ADB != nil {
			f = f.ADB(fields)
		}
		if !f.Optional {
			return nil, 0, false, asn1Fail("field missing")
		}
	}
	return &Value{DER: in[:p], Fields: fields}, p, false, nil
}

// templateD2I is asn1_template_ex_d2i: f's item, under its EXPLICIT tag.
func templateD2I(in []byte, f Field, opt bool, depth int) (*Value, int, bool, error) {
	if f.Explicit < 0 {
		return noExpD2I(in, f, opt, depth)
	}
	t, err := checkTLen(in, f.Explicit, classContext, opt)
	if err != nil {
		return nil, 0, false, nested(err)
	}
	if t.absent {
		return nil, 0, true, nil
	}
	if !t.cst {
		return nil, 0, false, asn1Fail("explicit tag not constructed")
	}
	v, n, _, err := noExpD2I(in[t.hlen:t.hlen+t.plen], f, false, depth)
	if err != nil {
		return nil, 0, false, nested(err)
	}
	p, l := t.hlen+n, t.plen-n
	if t.inf {
		if !isEOC(in[p : p+l]) {
			return nil, 0, false, asn1Fail("missing eoc")
		}
		p += 2
	} else if l != 0 {
		return nil, 0, false, asn1Fail("explicit length mismatch")
	}
	return v, p, false, nil
}

// noExpD2I is asn1_template_noexp_d2i: f's item, a SEQUENCE OF or SET OF's elements, or under its
// IMPLICIT tag.
func noExpD2I(in []byte, f Field, opt bool, depth int) (*Value, int, bool, error) {
	it := f.Item
	if it.kind != kindSeqOf && it.kind != kindSetOf {
		tag, class := -1, byte(0)
		if f.Implicit >= 0 {
			tag, class = f.Implicit, classContext
		}
		v, n, absent, err := itemD2I(in, it, tag, class, opt, depth)
		if err != nil {
			return nil, 0, false, nested(err)
		}
		return v, n, absent, nil
	}
	tag, class := tagSequence, byte(classUniversal)
	if it.kind == kindSetOf {
		tag = tagSet
	}
	if f.Implicit >= 0 {
		tag, class = f.Implicit, classContext
	}
	t, err := checkTLen(in, tag, class, opt)
	if err != nil {
		return nil, 0, false, nested(err)
	}
	if t.absent {
		return nil, 0, true, nil
	}
	p, l, eoc := t.hlen, t.plen, t.inf
	var items []*Value
	for l > 0 {
		if isEOC(in[p : p+l]) {
			if !eoc {
				return nil, 0, false, asn1Fail("unexpected eoc")
			}
			p, eoc = p+2, false
			break
		}
		v, n, _, err := itemD2I(in[p:p+l], it.elem, -1, 0, false, depth)
		if err != nil {
			return nil, 0, false, nested(err)
		}
		items = append(items, v)
		p, l = p+n, l-n
	}
	if eoc {
		return nil, 0, false, asn1Fail("missing eoc")
	}
	return &Value{DER: in[:p], Items: items}, p, false, nil
}

// primD2I is asn1_d2i_ex_primitive.
func primD2I(in []byte, it *Item, tag int, class byte, opt bool) (*Value, int, bool, error) {
	utype := it.utype
	if it.kind == kindBignum || it.kind == kindInt32 {
		utype = tagInteger
	}
	if it.kind == kindAny {
		if tag >= 0 {
			return nil, 0, false, asn1Fail("illegal tagged any")
		}
		if opt {
			return nil, 0, false, asn1Fail("illegal optional any")
		}
		t, err := checkTLen(in, -1, 0, false)
		if err != nil {
			return nil, 0, false, nested(err)
		}
		utype = t.tag
		if t.class != classUniversal {
			utype = tagOther
		}
	}
	if tag < 0 {
		tag, class = utype, classUniversal
	}
	t, err := checkTLen(in, tag, class, opt)
	if err != nil {
		return nil, 0, false, nested(err)
	}
	if t.absent {
		return nil, 0, true, nil
	}
	p := t.hlen
	var cont []byte
	var end int
	switch {
	case utype == tagSequence || utype == tagSet || utype == tagOther:
		if utype != tagOther && !t.cst {
			return nil, 0, false, asn1Fail("type not constructed")
		}
		end = p + t.plen
		if t.inf {
			n, err := findEnd(in[p : p+t.plen])
			if err != nil {
				return nil, 0, false, err
			}
			end = p + n
		}
		cont = in[:end]
	case t.cst:
		switch utype {
		case tagNull, tagBoolean, tagOID, tagInteger, tagEnumerated:
			return nil, 0, false, asn1Fail("type not primitive")
		}
		var buf []byte
		n, err := collect(in[p:p+t.plen], t.inf, 0, &buf)
		if err != nil {
			return nil, 0, false, err
		}
		cont, end = buf, p+n
	default:
		cont, end = in[p:p+t.plen], p+t.plen
	}
	switch it.kind {
	case kindInt32:
		err = int32Check(cont)
	case kindPrim, kindAny:
		err = contentCheck(cont, utype)
	}
	if err != nil {
		return nil, 0, false, err
	}
	return &Value{DER: in[:end], Bytes: cont, Tag: utype}, end, false, nil
}

// int32Check is uint32_c2i's checks of an INT32's content; no content is zero.
func int32Check(c []byte) error {
	if len(c) == 0 {
		return nil
	}
	if illegalPadding(c) {
		return asn1Fail("illegal padding")
	}
	size := len(c)
	if size > 1 && (c[0] == 0 || c[0] == 0xff && slices.ContainsFunc(c[1:], func(b byte) bool { return b != 0 })) {
		size--
	}
	n := new(big.Int).SetBytes(c)
	if c[0]&0x80 != 0 {
		n.Sub(n, new(big.Int).Lsh(big.NewInt(1), uint(8*len(c))))
	}
	switch {
	case size > 8, n.Cmp(big.NewInt(math.MaxInt32)) > 0:
		return asn1Fail("too large")
	case n.Cmp(big.NewInt(math.MinInt32)) < 0:
		return asn1Fail("too small")
	}
	return nil
}

// contentCheck is asn1_ex_c2i's checks of a primitive's content.
func contentCheck(c []byte, utype int) error {
	switch utype {
	case tagOID:
		if len(c) == 0 || c[len(c)-1]&0x80 != 0 {
			return asn1Fail("invalid object encoding")
		}
		for i, b := range c {
			if b == 0x80 && (i == 0 || c[i-1]&0x80 == 0) {
				return asn1Fail("invalid object encoding")
			}
		}
	case tagNull:
		if len(c) != 0 {
			return asn1Fail("null is wrong length")
		}
	case tagBoolean:
		if len(c) != 1 {
			return asn1Fail("boolean is wrong length")
		}
	case tagBitString:
		if len(c) < 1 {
			return asn1Fail("string too short")
		}
		if c[0] > 7 {
			return asn1Fail("invalid bit string bits left")
		}
	case tagInteger, tagEnumerated:
		if len(c) == 0 {
			return asn1Fail("illegal zero content")
		}
		if illegalPadding(c) {
			return asn1Fail("illegal padding")
		}
	case tagBMPString:
		if len(c)&1 != 0 {
			return asn1Fail("bmpstring is wrong length")
		}
	case tagUniversal:
		if len(c)&3 != 0 {
			return asn1Fail("universalstring is wrong length")
		}
	}
	return nil
}

// illegalPadding is c2i_ibuf's check of an INTEGER's content: whether it has a leading byte it
// does not need.
func illegalPadding(c []byte) bool {
	if len(c) < 2 {
		return false
	}
	pad := c[0] == 0
	if c[0] == 0xff {
		for _, b := range c[1:] {
			pad = pad || b != 0
		}
	}
	return pad && c[0]&0x80 == c[1]&0x80
}

// collect is asn1_collect: a constructed string's parts, joined into buf; it returns the bytes read.
func collect(in []byte, inf bool, depth int, buf *[]byte) (int, error) {
	p, l := 0, len(in)
	for l > 0 {
		q := p
		if isEOC(in[p : p+l]) {
			if !inf {
				return 0, asn1Fail("unexpected eoc")
			}
			p, inf = p+2, false
			break
		}
		t, err := checkTLen(in[p:p+l], -1, 0, false)
		if err != nil {
			return 0, nested(err)
		}
		p += t.hlen
		if t.cst {
			if depth >= maxStringNest {
				return 0, asn1Fail("nested asn1 string")
			}
			n, err := collect(in[p:p+t.plen], t.inf, depth+1, buf)
			if err != nil {
				return 0, err
			}
			p += n
		} else {
			*buf = append(*buf, in[p:p+t.plen]...)
			p += t.plen
		}
		l -= p - q
	}
	if inf {
		return 0, asn1Fail("missing eoc")
	}
	return p, nil
}

// findEnd is asn1_find_end: the length of an indefinite length item's content and its
// end-of-contents octets.
func findEnd(in []byte) (int, error) {
	expected, p, l := 1, 0, len(in)
	for l > 0 {
		if isEOC(in[p : p+l]) {
			p += 2
			if expected--; expected == 0 {
				break
			}
			l -= 2
			continue
		}
		q := p
		t, err := checkTLen(in[p:p+l], -1, 0, false)
		if err != nil {
			return 0, nested(err)
		}
		p += t.hlen
		if t.inf {
			expected++
		} else {
			p += t.plen
		}
		l -= p - q
	}
	if expected != 0 {
		return 0, asn1Fail("missing eoc")
	}
	return p, nil
}
