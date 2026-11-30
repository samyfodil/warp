// Package nodeutil is node's lib/internal/util for core modules written in Go: the parts several
// share, with the primordials they call held per runtime as node's are.
package nodeutil

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

type primordialsKey struct{}

type primordials struct {
	toLowerCase, errorCtor, errorToString js.Value
}

// Capture takes r's primordials from its globals, as node does before any script runs; without it
// they are taken on first use.
func Capture(r *js.Runtime) error {
	_, err := of(r)
	return err
}

func of(r *js.Runtime) (*primordials, error) {
	if p, ok := r.Data(primordialsKey{}).(*primordials); ok {
		return p, nil
	}
	p := &primordials{}
	err := r.Unscoped(func() (err error) {
		if p.toLowerCase, err = goutil.Global(r, "String", "prototype", "toLowerCase"); err != nil {
			return err
		}
		if p.errorCtor, err = goutil.Global(r, "Error"); err != nil {
			return err
		}
		p.errorToString, err = goutil.Global(r, "Error", "prototype", "toString")
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(primordialsKey{}, p)
	return p, nil
}

// Error is node's Error primordial: the realm's Error constructor, whatever the global is now.
func Error(r *js.Runtime) (js.Value, error) {
	p, err := of(r)
	if err != nil {
		return js.Value{}, err
	}
	return p.errorCtor, nil
}

// ErrorPrototypeToString is node's ErrorPrototypeToString primordial.
func ErrorPrototypeToString(r *js.Runtime) (js.Value, error) {
	p, err := of(r)
	if err != nil {
		return js.Value{}, err
	}
	return p.errorToString, nil
}

// ToLowerCase is StringPrototypeToLowerCase(v): v made a string, lowercased.
func ToLowerCase(r *js.Runtime, v js.Value) (string, error) {
	p, err := of(r)
	if err != nil {
		return "", err
	}
	s, err := p.toLowerCase.Call(v)
	if err != nil {
		return "", err
	}
	return s.String(), nil
}

// Encodings are node's encodings, each at its index in the string_decoder binding's (encodingsMap).
var Encodings = []string{"ascii", "utf8", "base64", "utf16le", "latin1", "hex", "buffer", "base64url"}

// EncodingIndex is encodingsMap[name].
func EncodingIndex(name string) (int, bool) {
	for i, e := range Encodings {
		if e == name {
			return i, true
		}
	}
	return 0, false
}

// NormalizeEncoding is normalizeEncoding(enc): the canonical name, ok false when enc names none.
func NormalizeEncoding(r *js.Runtime, enc js.Value) (string, bool, error) {
	is := func(s string) bool { return enc.IsString() && enc.String() == s }
	if enc.IsNullish() || is("utf8") || is("utf-8") {
		return "utf8", true, nil
	}
	lv, err := enc.Get("length")
	if err != nil {
		return "", false, err
	}
	length := -1.0
	if lv.IsNumber() {
		length, _ = lv.ToNumber()
	}
	lower := func() (string, error) { return ToLowerCase(r, enc) }
	match := func(exact []string, folded string, name string) (string, bool, error) {
		for _, e := range exact {
			if is(e) {
				return name, true, nil
			}
		}
		l, err := lower()
		if err != nil || l != folded {
			return "", false, err
		}
		return name, true, nil
	}
	switch length {
	case 4:
		if is("UTF8") {
			return "utf8", true, nil
		}
		if is("ucs2") || is("UCS2") {
			return "utf16le", true, nil
		}
		l, err := lower()
		if err != nil {
			return "", false, err
		}
		switch l {
		case "utf8":
			return "utf8", true, nil
		case "ucs2":
			return "utf16le", true, nil
		}
	case 3:
		return match([]string{"hex", "HEX"}, "hex", "hex")
	case 5:
		for _, c := range [][2]string{{"ascii", "ascii"}, {"ucs-2", "utf16le"}, {"UTF-8", "utf8"}, {"ASCII", "ascii"}, {"UCS-2", "utf16le"}} {
			if is(c[0]) {
				return c[1], true, nil
			}
		}
		l, err := lower()
		if err != nil {
			return "", false, err
		}
		switch l {
		case "utf-8":
			return "utf8", true, nil
		case "ascii":
			return "ascii", true, nil
		case "ucs-2":
			return "utf16le", true, nil
		}
	case 6:
		for _, c := range [][2]string{{"base64", "base64"}, {"latin1", "latin1"}, {"binary", "latin1"}, {"BASE64", "base64"}, {"LATIN1", "latin1"}, {"BINARY", "latin1"}} {
			if is(c[0]) {
				return c[1], true, nil
			}
		}
		l, err := lower()
		if err != nil {
			return "", false, err
		}
		switch l {
		case "base64":
			return "base64", true, nil
		case "latin1", "binary":
			return "latin1", true, nil
		}
	case 7:
		return match([]string{"utf16le", "UTF16LE"}, "utf16le", "utf16le")
	case 8:
		return match([]string{"utf-16le", "UTF-16LE"}, "utf-16le", "utf16le")
	case 9:
		return match([]string{"base64url", "BASE64URL"}, "base64url", "base64url")
	default:
		if is("") {
			return "utf8", true, nil
		}
	}
	return "", false, nil
}
