package textcodec

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"
)

// Decoder is a streaming decoder of one encoding: Decode takes the next bytes, last on the final
// piece, and gives the text, ok false when Fatal and the input is ill-formed.
type Decoder interface {
	Decode(p []byte, last bool) (s string, ok bool)
}

// BytesDecoder is a Decoder that gives the text as UTF-8 bytes, which may be the input's own.
type BytesDecoder interface {
	DecodeBytes(p []byte, last bool) (b []byte, ok bool)
}

// UTF16Decoder is the Encoding Standard's UTF-16LE (or, with BigEndian, UTF-16BE) decoder.
type UTF16Decoder struct {
	BigEndian, Fatal, IgnoreBOM bool

	lead     int  // a code unit's first byte, -1 for none
	surr     rune // a lead surrogate waiting for its trail, 0 for none
	sawStart bool
}

// NewUTF16Decoder is a UTF16Decoder ready for its first byte.
func NewUTF16Decoder(bigEndian, fatal, ignoreBOM bool) *UTF16Decoder {
	return &UTF16Decoder{BigEndian: bigEndian, Fatal: fatal, IgnoreBOM: ignoreBOM, lead: -1}
}

func (d *UTF16Decoder) Decode(p []byte, last bool) (string, bool) {
	var b strings.Builder
	b.Grow(len(p))
	bad := false
	emit := func(c rune) {
		if !d.sawStart {
			d.sawStart = true
			if c == 0xFEFF && !d.IgnoreBOM {
				return
			}
		}
		b.WriteRune(c)
	}
	for _, c := range p {
		if d.lead < 0 {
			d.lead = int(c)
			continue
		}
		var unit rune
		if d.BigEndian {
			unit = rune(d.lead)<<8 | rune(c)
		} else {
			unit = rune(c)<<8 | rune(d.lead)
		}
		d.lead = -1
		if d.surr != 0 {
			s := d.surr
			d.surr = 0
			if unit >= 0xDC00 && unit <= 0xDFFF {
				emit(0x10000 + (s-0xD800)<<10 + (unit - 0xDC00))
				continue
			}
			bad = true
			emit(utf8.RuneError)
		}
		switch {
		case unit >= 0xD800 && unit <= 0xDBFF:
			d.surr = unit
		case unit >= 0xDC00 && unit <= 0xDFFF:
			bad = true
			emit(utf8.RuneError)
		default:
			emit(unit)
		}
	}
	if last {
		if d.lead >= 0 || d.surr != 0 {
			bad = true
			emit(utf8.RuneError)
		}
		d.lead, d.surr, d.sawStart = -1, 0, false
	}
	if bad && d.Fatal {
		d.lead, d.surr, d.sawStart = -1, 0, false
		return "", false
	}
	return b.String(), true
}

// legacyDecoder is a streaming decoder over one of x/text's (the WHATWG legacy encodings), an
// incomplete sequence kept for the next piece.
type legacyDecoder struct {
	t       transform.Transformer
	pending []byte
	fatal   bool
}

func (d *legacyDecoder) Decode(p []byte, last bool) (string, bool) {
	src := p
	if len(d.pending) > 0 {
		src = append(d.pending, p...)
		d.pending = nil
	}
	dst := make([]byte, 0, len(src)*3+8)
	buf := make([]byte, len(src)*3+64)
	for len(src) > 0 || last {
		nDst, nSrc, err := d.t.Transform(buf, src, last)
		dst = append(dst, buf[:nDst]...)
		src = src[nSrc:]
		switch {
		case errors.Is(err, transform.ErrShortDst):
			buf = make([]byte, len(buf)*2)
			continue
		case errors.Is(err, transform.ErrShortSrc):
			d.pending = append([]byte(nil), src...)
			src = nil
		}
		break
	}
	if last {
		d.t.Reset()
	}
	// x/text's decoders replace an ill-formed sequence with U+FFFD rather than reporting it.
	if d.fatal && bytes.Contains(dst, []byte("\uFFFD")) {
		d.t.Reset()
		d.pending = nil
		return "", false
	}
	return string(dst), true
}

// utf8Decoder adapts UTF8Decoder to Decoder.
type utf8Decoder struct{ UTF8Decoder }

func (d *utf8Decoder) Decode(p []byte, last bool) (string, bool) {
	return d.UTF8Decoder.Decode(p, last)
}

// Lookup is the Encoding Standard's "get an encoding" for a label: its canonical name, or ok false
// for an unknown label, for "replacement", and for "x-user-defined" (which node's ICU lacks).
func Lookup(label string) (name string, ok bool) {
	label = strings.ToLower(strings.Trim(label, "\t\n\f\r "))
	enc, err := htmlindex.Get(label)
	if err != nil || enc == encoding.Replacement {
		return "", false
	}
	name, err = htmlindex.Name(enc)
	if err != nil || name == "x-user-defined" {
		return "", false
	}
	return name, true
}

// NewDecoder is a streaming decoder for the encoding a canonical name (Lookup's) names.
func NewDecoder(name string, fatal, ignoreBOM bool) Decoder {
	switch name {
	case "utf-8":
		return &utf8Decoder{UTF8Decoder{Fatal: fatal, IgnoreBOM: ignoreBOM}}
	case "utf-16le":
		return NewUTF16Decoder(false, fatal, ignoreBOM)
	case "utf-16be":
		return NewUTF16Decoder(true, fatal, ignoreBOM)
	}
	enc, err := htmlindex.Get(name)
	if err != nil {
		return &utf8Decoder{UTF8Decoder{Fatal: fatal, IgnoreBOM: ignoreBOM}}
	}
	return &legacyDecoder{t: enc.NewDecoder(), fatal: fatal}
}
