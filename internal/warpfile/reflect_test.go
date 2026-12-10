package warpfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/warpfile/gen"
)

// TestCodecGeneratedUpToDate runs the generator (internal/warpfile/gen) against this build's
// bytecode types and compares with the committed codec_generated.go: a field added to an Artifact
// type is not stored until the file is generated again.
func TestCodecGeneratedUpToDate(t *testing.T) {
	got, err := gen.Generate()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("codec_generated.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("codec_generated.go is stale: run `go generate ./internal/warpfile` and commit the result")
	}
}

// TestCodecFilled checks the generated codec against the walk over the types it was generated from
// (reflectEncode, reflectDecode) on values with every field set, so each generated encoder and
// decoder runs. Ablate: swap two fields' statements in a generated encoder (fails), or drop a
// map's key sort (fails: Go randomizes the map's order).
func TestCodecFilled(t *testing.T) {
	art := &bytecode.Artifact{}
	fill(reflect.ValueOf(art).Elem(), new(int), 0)
	if err := CheckCodec(art); err != nil {
		t.Fatal(err)
	}
}

// CheckCodec checks that the generated codec writes exactly the bytes the type walk does for art's
// functions and its other fields, reads back what the walk reads, and refuses every truncation of
// them, as the walk does.
func CheckCodec(art *bytecode.Artifact) error {
	m := *art
	m.Code, m.Constants, m.WideConstants, m.Funcs, m.Strings, m.BigInts = nil, nil, nil, nil, nil, nil
	funcs := art.Funcs
	wrap := [2]string{"pre", "post"}
	for _, c := range []struct {
		name string
		gen  []byte
		ref  []byte
		dec  func(r *valueReader) (any, error)
		want any
	}{
		{"funcs", encodeFuncs(nil, &funcs), reflectEncode(nil, reflect.ValueOf(funcs)), func(r *valueReader) (any, error) {
			var v []bytecode.FuncProto
			return v, r.decodeFuncs(&v)
		}, funcs},
		{"meta", encodeMeta(nil, &m), reflectEncode(nil, reflect.ValueOf(&m).Elem()), func(r *valueReader) (any, error) {
			var v bytecode.Artifact
			err := r.decodeMeta(&v)
			return v, err
		}, m},
		{"wrap", encodeWrap(nil, &wrap), reflectEncode(nil, reflect.ValueOf(wrap)), func(r *valueReader) (any, error) {
			var v [2]string
			return v, r.decodeWrap(&v)
		}, wrap},
	} {
		if !bytes.Equal(c.gen, c.ref) {
			return fmt.Errorf("%s: generated encoding differs from the type walk's (%d vs %d bytes)", c.name, len(c.gen), len(c.ref))
		}
		r := &valueReader{b: c.gen}
		got, err := c.dec(r)
		if err != nil || len(r.b) != 0 {
			return fmt.Errorf("%s: decode: %v, %d bytes left", c.name, err, len(r.b))
		}
		want := reflect.New(reflect.TypeOf(c.want)).Elem()
		if err := (&valueReader{b: c.ref}).reflectDecode(want); err != nil {
			return fmt.Errorf("%s: type walk decode: %v", c.name, err)
		}
		if !reflect.DeepEqual(got, want.Interface()) || !reflect.DeepEqual(got, c.want) {
			return fmt.Errorf("%s: generated decode differs from the type walk's or from the value", c.name)
		}
		step := max(1, len(c.gen)/4096)
		for n := 0; n < len(c.gen); n += step {
			r := &valueReader{b: c.gen[:n]}
			_, err := c.dec(r)
			ref := (&valueReader{b: c.gen[:n]}).reflectDecode(reflect.New(reflect.TypeOf(c.want)).Elem())
			if err == nil || ref == nil {
				return fmt.Errorf("%s: a truncation to %d bytes decodes (generated %v, type walk %v)", c.name, n, err, ref)
			}
			if !errors.Is(err, ErrMalformed) {
				return fmt.Errorf("%s: a truncation to %d bytes: %v", c.name, n, err)
			}
		}
	}
	return nil
}

// fill sets every field of v, which seed varies: two elements in a slice, two entries in a map, a
// value behind a pointer, to a bound on those (depth) for types that hold themselves.
func fill(v reflect.Value, seed *int, depth int) {
	*seed++
	s := *seed
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(s%2 == 1)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		x := int64(s * 37)
		if s%3 == 0 {
			x = -x
		}
		if v.OverflowInt(x) {
			x %= 100
		}
		v.SetInt(x)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		x := uint64(s * 131)
		if v.OverflowUint(x) {
			x %= 200
		}
		v.SetUint(x)
	case reflect.String:
		v.SetString(fmt.Sprintf("s%d", s))
	case reflect.Slice:
		if depth > 6 {
			return
		}
		n := 2
		if s%5 == 0 {
			n = 0 // empty, not nil
		}
		sl := reflect.MakeSlice(v.Type(), n, n)
		for i := range n {
			fill(sl.Index(i), seed, depth+1)
		}
		v.Set(sl)
	case reflect.Map:
		if depth > 6 {
			return
		}
		m := reflect.MakeMap(v.Type())
		for range 2 {
			k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			fill(k, seed, depth+1)
			fill(e, seed, depth+1)
			m.SetMapIndex(k, e)
		}
		v.Set(m)
	case reflect.Array:
		for i := range v.Len() {
			fill(v.Index(i), seed, depth)
		}
	case reflect.Pointer:
		if depth > 6 {
			return
		}
		p := reflect.New(v.Type().Elem())
		fill(p.Elem(), seed, depth+1)
		v.Set(p)
	case reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i), seed, depth)
		}
	}
}

// The walk over the stored types the format was first written as, which the generated codec must
// match byte for byte.

func reflectEncode(out []byte, v reflect.Value) []byte {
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
			out = reflectEncode(out, v.Index(i))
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
			out = reflectEncode(out, k)
			out = reflectEncode(out, v.MapIndex(k))
		}
		return out
	case reflect.Array:
		for i := range v.Len() {
			out = reflectEncode(out, v.Index(i))
		}
		return out
	case reflect.Pointer:
		if v.IsNil() {
			return append(out, 0)
		}
		return reflectEncode(append(out, 1), v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			out = reflectEncode(out, v.Field(i))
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

func (r *valueReader) reflectDecode(v reflect.Value) error {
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
			if err := r.reflectDecode(s.Index(i)); err != nil {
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
			if err := r.reflectDecode(k); err != nil {
				return err
			}
			if err := r.reflectDecode(e); err != nil {
				return err
			}
			m.SetMapIndex(k, e)
		}
		v.Set(m)
	case reflect.Array:
		for i := range v.Len() {
			if err := r.reflectDecode(v.Index(i)); err != nil {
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
		if err := r.reflectDecode(p.Elem()); err != nil {
			return err
		}
		v.Set(p)
	case reflect.Struct:
		for i := range v.NumField() {
			if err := r.reflectDecode(v.Field(i)); err != nil {
				return err
			}
		}
	default:
		return ErrMalformed
	}
	return nil
}

var rowsType = reflect.TypeFor[[][]uint32]()

func appendFast(out []byte, v reflect.Value) ([]byte, bool) {
	if v.Type() == rowsType {
		return appendSparseRows(out, v.Interface().([][]uint32)), true
	}
	if !v.CanAddr() {
		return out, false
	}
	switch p := v.Addr().Interface().(type) {
	case *[]uint32:
		if *p == nil {
			return append(out, 0), true
		}
		out = binary.AppendUvarint(out, uint64(len(*p))+1)
		for _, x := range *p {
			out = binary.AppendUvarint(out, uint64(x))
		}
		return out, true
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

func (r *valueReader) decodeFast(v reflect.Value) (bool, error) {
	if !v.CanAddr() {
		return false, nil
	}
	var err error
	switch p := v.Addr().Interface().(type) {
	case *[][]uint32:
		*p, err = r.sparseRows()
	case *[]uint32:
		var n int
		var isNil bool
		if n, isNil, err = r.count(); err != nil || isNil {
			return true, err
		}
		xs := make([]uint32, n)
		for k := range xs {
			x, err := r.uvarint()
			if err != nil || x > math.MaxUint32 {
				return true, ErrMalformed
			}
			xs[k] = uint32(x)
		}
		*p = xs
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
