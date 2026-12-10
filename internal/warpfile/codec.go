package warpfile

import (
	"encoding/binary"
	"math"
)

// The structural codec for the parts of an Artifact that are plain data (FuncProto, the template
// and module tables, the name lists) is generated from their Go types (codec_generated.go, from
// internal/warpfile/gen), so a field added to bytecode later is stored once the file is generated
// again, and TestCodecGeneratedUpToDate fails until it is. Here are the pieces it calls.

//go:generate go run ./gen/cmd -out=codec_generated.go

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

// flag reads a bool's byte, or a pointer's presence.
func (r *valueReader) flag() (bool, error) {
	if len(r.b) == 0 || r.b[0] > 1 {
		return false, ErrMalformed
	}
	b := r.b[0] == 1
	r.b = r.b[1:]
	return b, nil
}

func appendBool(out []byte, b bool) []byte {
	if b {
		return append(out, 1)
	}
	return append(out, 0)
}

func appendString(out []byte, s string) []byte {
	out = binary.AppendUvarint(out, uint64(len(s)))
	return append(out, s...)
}

func readBool[T ~bool](r *valueReader, v *T) error {
	b, err := r.flag()
	if err != nil {
		return err
	}
	*v = T(b)
	return nil
}

func readString[T ~string](r *valueReader, v *T) error {
	n, err := r.uvarint()
	if err != nil || n > uint64(len(r.b)) {
		return ErrMalformed
	}
	*v = T(r.b[:n])
	r.b = r.b[n:]
	return nil
}

// readInt reads a varint, which must fit in T.
func readInt[T ~int | ~int8 | ~int16 | ~int32 | ~int64](r *valueReader, v *T) error {
	n, err := r.varint()
	if err != nil || int64(T(n)) != n {
		return ErrMalformed
	}
	*v = T(n)
	return nil
}

// readUint reads a uvarint, which must fit in T.
func readUint[T ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64](r *valueReader, v *T) error {
	n, err := r.uvarint()
	if err != nil || uint64(T(n)) != n {
		return ErrMalformed
	}
	*v = T(n)
	return nil
}

func (r *valueReader) decRows(v *[][]uint32) error {
	rows, err := r.sparseRows()
	if err != nil {
		return err
	}
	*v = rows
	return nil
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
