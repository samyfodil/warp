package warpfile

import (
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"sort"
)

// The structural codec for the parts of an Artifact that are plain data (FuncProto, the template
// and module tables, the name lists): it walks the Go type, so a field added to bytecode later is
// serialized without touching this file, and the round-trip test fails for a type it cannot encode.
// Integers are varints, a slice or map writes 0 for nil and len+1 otherwise (so nil and empty both
// survive), a pointer writes 0 or 1.

func encodeValue(out []byte, v reflect.Value) []byte {
	if out, ok := appendFast(out, v); ok {
		return out
	}
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			return append(out, 1)
		}
		return append(out, 0)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return binary.AppendVarint(out, v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return binary.AppendUvarint(out, v.Uint())
	case reflect.String:
		out = binary.AppendUvarint(out, uint64(v.Len()))
		return append(out, v.String()...)
	case reflect.Slice:
		if v.IsNil() {
			return append(out, 0)
		}
		out = binary.AppendUvarint(out, uint64(v.Len())+1)
		for i := range v.Len() {
			out = encodeValue(out, v.Index(i))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return append(out, 0)
		}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return keyLess(keys[i], keys[j]) })
		out = binary.AppendUvarint(out, uint64(len(keys))+1)
		for _, k := range keys {
			out = encodeValue(out, k)
			out = encodeValue(out, v.MapIndex(k))
		}
		return out
	case reflect.Array:
		for i := range v.Len() {
			out = encodeValue(out, v.Index(i))
		}
		return out
	case reflect.Pointer:
		if v.IsNil() {
			return append(out, 0)
		}
		return encodeValue(append(out, 1), v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			out = encodeValue(out, v.Field(i))
		}
		return out
	}
	panic(fmt.Sprintf("warpfile: cannot encode %s", v.Type()))
}

func keyLess(a, b reflect.Value) bool {
	switch a.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() < b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return a.Uint() < b.Uint()
	case reflect.String:
		return a.String() < b.String()
	}
	panic(fmt.Sprintf("warpfile: cannot order map keys of %s", a.Type()))
}

type valueReader struct {
	b []byte
}

func (r *valueReader) uvarint() (uint64, error) {
	n, w := binary.Uvarint(r.b)
	if w <= 0 {
		return 0, ErrMalformed
	}
	r.b = r.b[w:]
	return n, nil
}

func (r *valueReader) varint() (int64, error) {
	n, w := binary.Varint(r.b)
	if w <= 0 {
		return 0, ErrMalformed
	}
	r.b = r.b[w:]
	return n, nil
}

// count reads a length that must fit in what remains of the payload (every element takes at least a
// byte), which bounds every allocation by the input size.
func (r *valueReader) count() (n int, isNil bool, err error) {
	c, err := r.uvarint()
	if err != nil {
		return 0, false, err
	}
	if c == 0 {
		return 0, true, nil
	}
	c--
	if c > uint64(len(r.b)) {
		return 0, false, ErrMalformed
	}
	return int(c), false, nil
}

func (r *valueReader) decode(v reflect.Value) error {
	if ok, err := r.decodeFast(v); ok {
		return err
	}
	switch v.Kind() {
	case reflect.Bool:
		if len(r.b) == 0 || r.b[0] > 1 {
			return ErrMalformed
		}
		v.SetBool(r.b[0] == 1)
		r.b = r.b[1:]
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := r.varint()
		if err != nil || v.OverflowInt(n) {
			return ErrMalformed
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := r.uvarint()
		if err != nil || v.OverflowUint(n) {
			return ErrMalformed
		}
		v.SetUint(n)
	case reflect.String:
		n, err := r.uvarint()
		if err != nil || n > uint64(len(r.b)) {
			return ErrMalformed
		}
		v.SetString(string(r.b[:n]))
		r.b = r.b[n:]
	case reflect.Slice:
		n, isNil, err := r.count()
		if err != nil {
			return err
		}
		if isNil {
			return nil
		}
		s := reflect.MakeSlice(v.Type(), n, n)
		for i := range n {
			if err := r.decode(s.Index(i)); err != nil {
				return err
			}
		}
		v.Set(s)
	case reflect.Map:
		n, isNil, err := r.count()
		if err != nil {
			return err
		}
		if isNil {
			return nil
		}
		m := reflect.MakeMapWithSize(v.Type(), n)
		for range n {
			k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			if err := r.decode(k); err != nil {
				return err
			}
			if err := r.decode(e); err != nil {
				return err
			}
			m.SetMapIndex(k, e)
		}
		v.Set(m)
	case reflect.Array:
		for i := range v.Len() {
			if err := r.decode(v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Pointer:
		if len(r.b) == 0 || r.b[0] > 1 {
			return ErrMalformed
		}
		present := r.b[0] == 1
		r.b = r.b[1:]
		if !present {
			return nil
		}
		p := reflect.New(v.Type().Elem())
		if err := r.decode(p.Elem()); err != nil {
			return err
		}
		v.Set(p)
	case reflect.Struct:
		for i := range v.NumField() {
			if err := r.decode(v.Field(i)); err != nil {
				return err
			}
		}
	default:
		return ErrMalformed
	}
	return nil
}

// Rows of numbers skip the walk over their type, reached through a pointer so no slice is boxed into
// an interface on its way: the bytes the walk writes (each integer a varint, in order).

var rowsType = reflect.TypeFor[[][]uint32]()

// appendFast is encodeValue for the types with a fast path; false for any other.
func appendFast(out []byte, v reflect.Value) ([]byte, bool) {
	if v.Type() == rowsType {
		// Always this encoding, addressable or not: the reader knows no other for rows.
		return appendSparseRows(out, v.Interface().([][]uint32)), true
	}
	if !v.CanAddr() {
		return out, false
	}
	switch p := v.Addr().Interface().(type) {
	case *[]uint32:
		return appendUints(out, *p), true
	case *[]int32:
		if *p == nil {
			return append(out, 0), true
		}
		out = binary.AppendUvarint(out, uint64(len(*p))+1)
		for _, x := range *p {
			out = binary.AppendVarint(out, int64(x))
		}
		return out, true
	}
	return out, false
}

// appendSparseRows writes rows of mostly zero words (a prog's per-instruction class tables): each
// row's length, then its non-zero words as (gap from the previous one, value).
func appendSparseRows(out []byte, rows [][]uint32) []byte {
	if rows == nil {
		return append(out, 0)
	}
	out = binary.AppendUvarint(out, uint64(len(rows))+1)
	for _, row := range rows {
		if row == nil {
			out = append(out, 0)
			continue
		}
		out = binary.AppendUvarint(out, uint64(len(row))+1)
		nz := 0
		for _, x := range row {
			if x != 0 {
				nz++
			}
		}
		out = binary.AppendUvarint(out, uint64(nz))
		last := -1
		for i, x := range row {
			if x != 0 {
				out = binary.AppendUvarint(out, uint64(i-last-1))
				out = binary.AppendUvarint(out, uint64(x))
				last = i
			}
		}
	}
	return out
}

// maxSparseRow bounds a sparse row's length, which its encoding does not (zeros take no bytes).
const maxSparseRow = 1 << 24

func appendUints[T ~uint32](out []byte, xs []T) []byte {
	if xs == nil {
		return append(out, 0)
	}
	out = binary.AppendUvarint(out, uint64(len(xs))+1)
	for _, x := range xs {
		out = binary.AppendUvarint(out, uint64(x))
	}
	return out
}

// decodeFast is decode for the types with a fast path; false for any other.
func (r *valueReader) decodeFast(v reflect.Value) (bool, error) {
	if !v.CanAddr() {
		return false, nil
	}
	var err error
	switch p := v.Addr().Interface().(type) {
	case *[][]uint32:
		*p, err = r.sparseRows()
	case *[]uint32:
		*p, err = readUints[uint32](r)
	case *[]int32:
		var n int
		var isNil bool
		if n, isNil, err = r.count(); err != nil || isNil {
			return true, err
		}
		xs := make([]int32, n)
		for k := range xs {
			x, err := r.varint()
			if err != nil || x < math.MinInt32 || x > math.MaxInt32 {
				return true, ErrMalformed
			}
			xs[k] = int32(x)
		}
		*p = xs
	default:
		return false, nil
	}
	return true, err
}

func readUints[T ~uint32](r *valueReader) ([]T, error) {
	n, isNil, err := r.count()
	if err != nil || isNil {
		return nil, err
	}
	xs := make([]T, n)
	for k := range xs {
		x, err := r.uvarint()
		if err != nil || x > math.MaxUint32 {
			return nil, ErrMalformed
		}
		xs[k] = T(x)
	}
	return xs, nil
}

func (r *valueReader) sparseRows() ([][]uint32, error) {
	n, isNil, err := r.count()
	if err != nil || isNil {
		return nil, err
	}
	rows := make([][]uint32, n)
	for k := range rows {
		c, err := r.uvarint()
		if err != nil || c > maxSparseRow+1 {
			return nil, ErrMalformed
		}
		if c == 0 {
			continue
		}
		row := make([]uint32, c-1)
		nz, err := r.uvarint()
		if err != nil || nz > uint64(len(row)) {
			return nil, ErrMalformed
		}
		at := -1
		for range nz {
			gap, err := r.uvarint()
			if err != nil {
				return nil, ErrMalformed
			}
			x, err := r.uvarint()
			if err != nil || x == 0 || x > math.MaxUint32 || gap >= uint64(len(row)-at-1) {
				return nil, ErrMalformed
			}
			at += int(gap) + 1
			row[at] = uint32(x)
		}
		rows[k] = row
	}
	return rows, nil
}
