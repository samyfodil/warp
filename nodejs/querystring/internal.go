// Package querystring is Node.js's "querystring" core module and the internal/querystring module
// node's url code requires: node's lib/querystring.js and lib/internal/querystring.js (v23.11.1) in
// Go, over the UTF-16 code units node's string operations see.
package querystring

import (
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

type units = []uint16

// hexTable is "%XX" for each byte.
var hexTable = func() (t [256]string) {
	for i := range t {
		t[i] = "%" + strings.ToUpper(strconv.FormatInt(int64(i)+0x100, 16)[1:])
	}
	return
}()

// isHexTable marks the hex digits.
var isHexTable = func() (t [256]int8) {
	for _, c := range "0123456789abcdefABCDEF" {
		t[c] = 1
	}
	return
}()

// EncodeStr is node's encodeStr (lib/internal/querystring.js) for another module's tables: str
// with each code unit not in noEscape percent-encoded as UTF-8, by hex.
func EncodeStr(r *js.Runtime, str []uint16, noEscape func(uint16) bool, hex func(int) string) ([]uint16, error) {
	out, changed, err := encodeStr(r, str, noEscape, hex)
	if !changed {
		return str, err
	}
	return out, err
}

// HexTable is "%XX" for each byte.
func HexTable(b int) string { return hexTable[b] }

// encodeStr is node's encodeStr: each code unit not in noEscape percent-encoded as UTF-8, by hex.
// changed is false when str needed nothing escaped (node returns str itself then).
func encodeStr(r *js.Runtime, str units, noEscape func(uint16) bool, hex func(int) string) (out units, changed bool, err error) {
	n := len(str)
	if n == 0 {
		return units{}, false, nil
	}
	put := func(s string) { out = append(out, wtf8.Decode(s)...) }
	lastPos := 0
	i := 0
outer:
	for ; i < n; i++ {
		c := str[i]
		for c < 0x80 {
			if !noEscape(c) {
				if lastPos < i {
					out = append(out, str[lastPos:i]...)
				}
				lastPos = i + 1
				put(hex(int(c)))
			}
			if i++; i == n {
				break outer
			}
			c = str[i]
		}
		if lastPos < i {
			out = append(out, str[lastPos:i]...)
		}
		if c < 0x800 {
			lastPos = i + 1
			put(hex(int(0xC0 | c>>6)))
			put(hex(int(0x80 | c&0x3F)))
			continue
		}
		if c < 0xD800 || c >= 0xE000 {
			lastPos = i + 1
			put(hex(int(0xE0 | c>>12)))
			put(hex(int(0x80 | c>>6&0x3F)))
			put(hex(int(0x80 | c&0x3F)))
			continue
		}
		// A surrogate pair.
		i++
		if i >= n {
			return nil, false, errors.Coded(r, "URIError", "ERR_INVALID_URI", "URI malformed")
		}
		c2 := int(str[i] & 0x3FF)
		lastPos = i + 1
		cp := 0x10000 + (int(c&0x3FF)<<10 | c2)
		put(hex(0xF0 | cp>>18))
		put(hex(0x80 | cp>>12&0x3F))
		put(hex(0x80 | cp>>6&0x3F))
		put(hex(0x80 | cp&0x3F))
	}
	if lastPos == 0 {
		return str, false, nil
	}
	if lastPos < n {
		return append(out, str[lastPos:]...), true, nil
	}
	return out, true, nil
}

// loadInternal is internal/querystring: encodeStr, hexTable and isHexTable, for node's url code.
func loadInternal(r *js.Runtime, module js.Value) error {
	hexVals := make([]js.Value, len(hexTable))
	for i, h := range hexTable {
		v, err := r.ToValue(h)
		if err != nil {
			return err
		}
		hexVals[i] = v
	}
	hexArr, err := r.NewArray(hexVals...)
	if err != nil {
		return err
	}
	isHex, err := goutil.NewTypedArray(r, "Int8Array", 256)
	if err != nil {
		return err
	}
	b, _ := r.Bytes(isHex)
	for i, v := range isHexTable {
		b[i] = byte(v)
	}
	encode, err := r.NewFunction("encodeStr", func(call js.FunctionCall) (js.Value, error) {
		str := call.Argument(0)
		s, err := str.ToString()
		if err != nil {
			return js.Value{}, err
		}
		table, hex := call.Argument(1), call.Argument(2)
		noEscape := func(c uint16) bool {
			if b, ok := r.Bytes(table); ok && table.IsArrayBufferView() {
				return int(c) < len(b) && b[c] == 1
			}
			v, err := table.Get(strconv.Itoa(int(c)))
			if err != nil {
				return false
			}
			n, _ := v.ToNumber()
			return v.IsNumber() && n == 1
		}
		hexOf := func(i int) string {
			v, err := hex.Get(strconv.Itoa(i))
			if err != nil {
				return ""
			}
			return v.String()
		}
		if hex.SameAs(hexArr) {
			hexOf = func(i int) string { return hexTable[i] }
		}
		out, changed, err := encodeStr(r, wtf8.Decode(s), noEscape, hexOf)
		if err != nil || !changed {
			return str, err
		}
		return r.ToValue(wtf8.Encode(out))
	})
	if err != nil {
		return err
	}
	l, err := r.ToValue(3)
	if err != nil {
		return err
	}
	if err := encode.DefineDataProperty("length", l, false, false, true); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"encodeStr", encode}, {"hexTable", hexArr}, {"isHexTable", isHex}} {
		if err := exports.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() {
	builtin.RegisterInternal("internal/querystring", loadInternal)
}
