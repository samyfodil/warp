package runtime

import (
	"encoding/binary"
	"math"
	"math/big"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// array is docs/56 §7.82, Modules/arraymodule.c at v3.12.3. An array keeps its items, in the host's
// layout, in a bytearray cell of its record, which memoryview exports as the array (its format and
// item size, the array as obj) and whose exports block a resize with array's own BufferError. The
// record also keeps CPython's allocated count, so __sizeof__ follows array_resize's over-allocation.

// The fields of an array's record.
const (
	arTypecode  = iota // the typecode, a byte
	arStore            // the items: a bytearray
	arAllocated        // array_resize's allocated
)

const (
	akInt = iota
	akUint
	akFloat
	akUnicode
)

type arrayDescr struct {
	code   byte
	size   int
	kind   int
	format string // memoryview's format
	mfmt   int    // the machine format code __reduce_ex__ writes
}

// The machine format codes of _array_reconstructor (arraymodule.c's enum machine_format_code).
const (
	mfUnknown = -1
	mfUint8   = iota - 1
	mfInt8
	mfUint16LE
	mfUint16BE
	mfInt16LE
	mfInt16BE
	mfUint32LE
	mfUint32BE
	mfInt32LE
	mfInt32BE
	mfUint64LE
	mfUint64BE
	mfInt64LE
	mfInt64BE
	mfFloatLE
	mfFloatBE
	mfDoubleLE
	mfDoubleBE
	mfUTF16LE
	mfUTF16BE
	mfUTF32LE
	mfUTF32BE
)

// arrayDescrs are array's typecodes on the LP64 platforms, with a 4-byte wchar_t; arrayDescrsLLP64
// on Windows, with a 4-byte long and a 2-byte wchar_t.
var arrayDescrs, arrayDescrsLLP64 = makeArrayDescrs(8, 4), makeArrayDescrs(4, 2)

// arrayDescrList is the typecodes of this run's platform.
func (r *Runtime) arrayDescrList() []arrayDescr {
	if r.cLongSize() == 4 {
		return arrayDescrsLLP64
	}
	return arrayDescrs
}

func makeArrayDescrs(long, wchar int) []arrayDescr {
	umf, ufmt := mfUTF32LE, "w"
	if wchar == 2 {
		umf, ufmt = mfUTF16LE, "u"
	}
	intMF := func(size int, signed bool) int {
		m := map[int]int{1: mfUint8, 2: mfUint16LE, 4: mfUint32LE, 8: mfUint64LE}[size]
		if signed {
			if size == 1 {
				return mfInt8
			}
			return m + 2
		}
		return m
	}
	return []arrayDescr{
		{'b', 1, akInt, "b", intMF(1, true)}, {'B', 1, akUint, "B", intMF(1, false)}, {'u', wchar, akUnicode, ufmt, umf},
		{'h', 2, akInt, "h", intMF(2, true)}, {'H', 2, akUint, "H", intMF(2, false)}, {'i', 4, akInt, "i", intMF(4, true)},
		{'I', 4, akUint, "I", intMF(4, false)}, {'l', long, akInt, "l", intMF(long, true)}, {'L', long, akUint, "L", intMF(long, false)},
		{'q', 8, akInt, "q", intMF(8, true)}, {'Q', 8, akUint, "Q", intMF(8, false)}, {'f', 4, akFloat, "f", mfFloatLE},
		{'d', 8, akFloat, "d", mfDoubleLE},
	}
}

func (r *Runtime) arrayDescrOf(code byte) *arrayDescr {
	ds := r.arrayDescrList()
	for i := range ds {
		if ds[i].code == code {
			return &ds[i]
		}
	}
	return nil
}

// mformatSize is mformat_descriptors' item size of a machine format code.
func mformatSize(m int) int {
	switch {
	case m <= mfInt8:
		return 1
	case m <= mfInt16BE, m == mfUTF16LE, m == mfUTF16BE:
		return 2
	case m <= mfInt32BE, m == mfFloatLE, m == mfFloatBE, m == mfUTF32LE, m == mfUTF32BE:
		return 4
	}
	return 8
}

func (r *Runtime) arraySelf(v Value, method string) (mem.Ref, *arrayDescr, error) {
	if st, k, ok := r.ioKind(v); ok && k == ioArray {
		return st, r.arrayDescrOf(byte(r.ioInt(st, arTypecode))), nil
	}
	return 0, nil, raise("TypeError", "descriptor '%s' for 'array.array' objects doesn't apply to a '%s' object", method, r.typeName(v))
}

func (r *Runtime) isArray(v Value) bool {
	_, k, ok := r.ioKind(v)
	return ok && k == ioArray
}

// isArrayBuffer says fn is array.array's own __buffer__, which a subclass that defines none inherits.
func (r *Runtime) isArrayBuffer(fn Value) bool {
	b, ok := r.lookup(r.hostClasses["array.array"], "__buffer__")
	return ok && fn == b
}

func (r *Runtime) arrayStore(st mem.Ref) Value { return r.ioField(st, arStore) }

func (r *Runtime) arrayBytes(st mem.Ref) string { return r.bytesOf(r.arrayStore(st)) }

func (r *Runtime) arrayLen(st mem.Ref, d *arrayDescr) int {
	return r.baLen(mem.Ref(r.arrayStore(st).Payload)) / d.size
}

// arrayResize is array_resize's checks and over-allocation, then the new content.
func (r *Runtime) arrayResize(st mem.Ref, d *arrayDescr, data string) error {
	n, old := len(data)/d.size, r.arrayLen(st, d)
	if n != old {
		if err := r.arrayExportCheck(st); err != nil {
			return err
		}
	}
	if alloc := r.ioInt(st, arAllocated); !(alloc >= n && old < n+16) {
		switch {
		case n == 0:
			r.ioSetInt(st, arAllocated, 0)
		default:
			extra := 7
			if old < 8 {
				extra = 3
			}
			r.ioSetInt(st, arAllocated, n>>4+extra+n)
		}
	}
	return r.baStore(mem.Ref(r.arrayStore(st).Payload), data)
}

// arrayExportCheck refuses a resize while a view exports the array, after a collection has
// released the views the program dropped.
func (r *Runtime) arrayExportCheck(st mem.Ref) error {
	store := r.arrayStore(st)
	if r.exports(store) == 0 {
		return nil
	}
	r.collect(false)
	if r.exports(store) > 0 {
		return raise("BufferError", "cannot resize an array that is exporting buffers")
	}
	return nil
}

// arrayGet is the descriptor's getitem for item i of data.
func (r *Runtime) arrayGet(d *arrayDescr, data string, i int) (Value, error) {
	b := []byte(data[i*d.size : (i+1)*d.size])
	switch d.kind {
	case akFloat:
		if d.size == 4 {
			return Float(float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))), nil
		}
		return Float(math.Float64frombits(binary.LittleEndian.Uint64(b))), nil
	case akUnicode:
		var c uint32
		if d.size == 2 {
			c = uint32(binary.LittleEndian.Uint16(b))
		} else {
			c = binary.LittleEndian.Uint32(b)
		}
		if c > unicode.MaxRune {
			return Value{}, raise("ValueError", "chr() arg not in range(0x110000)")
		}
		return r.newStr(runeString(rune(c)))
	}
	var u uint64
	switch d.size {
	case 1:
		u = uint64(b[0])
	case 2:
		u = uint64(binary.LittleEndian.Uint16(b))
	case 4:
		u = uint64(binary.LittleEndian.Uint32(b))
	default:
		u = binary.LittleEndian.Uint64(b)
	}
	if d.kind == akInt {
		shift := 64 - 8*d.size
		return r.newBigInt64(int64(u<<shift) >> shift)
	}
	return r.newUint64(u)
}

// arrayLongOf is PyLong_AsLong through __index__: an int64 or CPython's errors.
func (r *Runtime) arrayIndexInt(v Value) (*big.Int, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return nil, err
	}
	return r.bigOf(iv), nil
}

// arrayItem is the descriptor's setitem conversion: v as the item's bytes.
func (r *Runtime) arrayItem(d *arrayDescr, v Value) ([]byte, error) {
	out := make([]byte, d.size)
	switch d.kind {
	case akFloat:
		f, err := r.floatArg(v)
		if err != nil {
			return nil, err
		}
		if d.size == 4 {
			binary.LittleEndian.PutUint32(out, math.Float32bits(float32(f)))
		} else {
			binary.LittleEndian.PutUint64(out, math.Float64bits(f))
		}
		return out, nil
	case akUnicode:
		u := r.unwrap(v)
		if u.Kind != value.KindString {
			return nil, raise("TypeError", "array item must be unicode character")
		}
		rs := runes(r.m.ReadString(mem.Ref(u.Payload)))
		if len(rs) != 1 {
			return nil, raise("TypeError", "array item must be unicode character")
		}
		if d.size == 2 {
			if rs[0] > 0xffff {
				return nil, raise("TypeError", "array item must be unicode character")
			}
			binary.LittleEndian.PutUint16(out, uint16(rs[0]))
		} else {
			binary.LittleEndian.PutUint32(out, uint32(rs[0]))
		}
		return out, nil
	}
	n, err := r.arrayIndexInt(v)
	if err != nil {
		return nil, err
	}
	rangeErr := func(what string, lo, hi int64, x int64) error {
		if x < lo {
			return raise("OverflowError", "%s is less than minimum", what)
		}
		if x > hi {
			return raise("OverflowError", "%s is greater than maximum", what)
		}
		return nil
	}
	// asLong is PyLong_AsLong, into the platform's C long.
	asLong := func() (int64, error) {
		if !n.IsInt64() || r.cLongSize() == 4 && (n.Int64() > math.MaxInt32 || n.Int64() < math.MinInt32) {
			return 0, raise("OverflowError", "Python int too large to convert to C long")
		}
		return n.Int64(), nil
	}
	var x uint64
	switch d.code {
	case 'b', 'h', 'H', 'i', 'l':
		l, err := asLong()
		if err != nil {
			return nil, err
		}
		switch d.code {
		case 'b':
			if err := rangeErr("signed short integer", math.MinInt16, math.MaxInt16, l); err != nil {
				return nil, err
			}
			if err := rangeErr("signed char", math.MinInt8, math.MaxInt8, l); err != nil {
				return nil, err
			}
		case 'h':
			if err := rangeErr("signed short integer", math.MinInt16, math.MaxInt16, l); err != nil {
				return nil, err
			}
		case 'H':
			if err := rangeErr("signed integer", math.MinInt32, math.MaxInt32, l); err != nil {
				return nil, err
			}
			if err := rangeErr("unsigned short", 0, math.MaxUint16, l); err != nil {
				return nil, err
			}
		case 'i':
			if err := rangeErr("signed integer", math.MinInt32, math.MaxInt32, l); err != nil {
				return nil, err
			}
		}
		x = uint64(l)
	case 'B':
		l, err := asLong()
		if err != nil {
			return nil, err
		}
		if err := rangeErr("unsigned byte integer", 0, math.MaxUint8, l); err != nil {
			return nil, err
		}
		x = uint64(l)
	case 'I', 'L':
		if n.Sign() < 0 {
			return nil, raise("OverflowError", "can't convert negative value to unsigned int")
		}
		limit := uint64(math.MaxUint64)
		if r.cLongSize() == 4 {
			limit = math.MaxUint32
		}
		if !n.IsUint64() || n.Uint64() > limit {
			return nil, raise("OverflowError", "Python int too large to convert to C unsigned long")
		}
		x = n.Uint64()
		if d.size == 4 && x > math.MaxUint32 {
			return nil, raise("OverflowError", "unsigned int is greater than maximum")
		}
	case 'q':
		if !n.IsInt64() {
			return nil, raise("OverflowError", "int too big to convert")
		}
		x = uint64(n.Int64())
	case 'Q':
		if n.Sign() < 0 {
			return nil, raise("OverflowError", "can't convert negative int to unsigned")
		}
		if !n.IsUint64() {
			return nil, raise("OverflowError", "int too big to convert")
		}
		x = n.Uint64()
	}
	switch d.size {
	case 1:
		out[0] = byte(x)
	case 2:
		binary.LittleEndian.PutUint16(out, uint16(x))
	case 4:
		binary.LittleEndian.PutUint32(out, uint32(x))
	default:
		binary.LittleEndian.PutUint64(out, x)
	}
	return out, nil
}

// newArray makes an array of cls (array.array or a subclass) with typecode d and data.
func (r *Runtime) newArray(cls Value, d *arrayDescr, data string) (Value, error) {
	store, err := r.newByteArray(data)
	if err != nil {
		return Value{}, err
	}
	r.hold(store)
	return r.ioNew(cls, ioArray, rawInt(int64(d.code)), store, rawInt(int64(len(data)/d.size)))
}

// arrayItems converts xs to items, all or nothing.
func (r *Runtime) arrayItems(d *arrayDescr, xs []Value) (string, error) {
	var b strings.Builder
	for _, x := range xs {
		item, err := r.arrayItem(d, x)
		if err != nil {
			return "", err
		}
		b.Write(item)
	}
	return b.String(), nil
}

// arrayUnicode is PyUnicode_AsWideChar of s: a code point per wchar_t, or a surrogate pair for one
// past the BMP in a 2-byte wchar_t; a lone surrogate is copied as it is.
func (r *Runtime) arrayUnicode(d *arrayDescr, s string) string {
	b := make([]byte, 0, len(s)*d.size)
	for _, c := range runes(s) {
		switch {
		case d.size == 4:
			b = binary.LittleEndian.AppendUint32(b, uint32(c))
		case c >= 0x10000:
			hi, lo := utf16.EncodeRune(c)
			b = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(b, uint16(hi)), uint16(lo))
		default:
			b = binary.LittleEndian.AppendUint16(b, uint16(c))
		}
	}
	return string(b)
}

// arrayTounicode is PyUnicode_FromWideChar of the items: a 2-byte wchar_t's surrogate pairs join,
// and a 4-byte one past U+10FFFF is a ValueError.
func (r *Runtime) arrayTounicode(d *arrayDescr, data string) (string, error) {
	rs := make([]rune, 0, len(data)/d.size)
	if d.size == 2 {
		for i := 0; i+2 <= len(data); i += 2 {
			c := rune(binary.LittleEndian.Uint16([]byte(data[i:])))
			if utf16.IsSurrogate(c) && c < 0xdc00 && i+4 <= len(data) {
				if lo := rune(binary.LittleEndian.Uint16([]byte(data[i+2:]))); lo >= 0xdc00 && lo <= 0xdfff {
					c, i = utf16.DecodeRune(c, lo), i+2
				}
			}
			rs = append(rs, c)
		}
		return runesString(rs), nil
	}
	for i := 0; i+4 <= len(data); i += 4 {
		c := binary.LittleEndian.Uint32([]byte(data[i:]))
		if c > unicode.MaxRune {
			return "", raise("ValueError", "character U+%x is not in range [U+0000; U+10ffff]", c)
		}
		rs = append(rs, rune(c))
	}
	return runesString(rs), nil
}

// arrayExtend is array_do_extend for an iterable that is not an array.
func (r *Runtime) arrayExtendIter(st mem.Ref, d *arrayDescr, iterable Value) error {
	it, err := r.getIter(iterable)
	if err != nil {
		return err
	}
	r.hold(it)
	for {
		x, ok, err := r.next(it)
		if err != nil || !ok {
			return err
		}
		item, err := r.arrayItem(d, x)
		if err != nil {
			return err
		}
		if err := r.arrayResize(st, d, r.arrayBytes(st)+string(item)); err != nil {
			return err
		}
	}
}

func (r *Runtime) arrayIndexArg(v Value, n int) (int, error) {
	if !r.indexable(v) {
		return 0, raise("TypeError", "array indices must be integers")
	}
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	b := r.bigOf(iv)
	if !b.IsInt64() {
		return 0, raise("IndexError", "cannot fit '%s' into an index-sized integer", r.typeName(v))
	}
	i := int(b.Int64())
	if i < 0 {
		i += n
	}
	return i, nil
}

func lazyInit2() {
	cls := "array.array"
	meth := func(name string, fn func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error)) {
		ioDef(cls, name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "unbound method array.%s() needs an argument", name)
			}
			st, d, err := r.arraySelf(args[0], name)
			if err != nil {
				return Value{}, err
			}
			return fn(r, args[0], st, d, args[1:])
		})
	}
	// clinicMeth registers a METH_METHOD method whose n arguments are positional-only.
	clinicMeth := func(name string, n int, fn func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, a []Value) (Value, error)) {
		p := &clinicParser{name, n, nil}
		ioKw(cls, name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "unbound method array.%s() needs an argument", name)
			}
			st, d, err := r.arraySelf(args[0], name)
			if err != nil {
				return Value{}, err
			}
			a, err := p.unpack(args[1:], kwn, kwv, n, n)
			if err != nil {
				return Value{}, err
			}
			return fn(r, args[0], st, d, a)
		})
	}
	noArgs := func(name string, args []Value) error {
		if len(args) != 0 {
			return raise("TypeError", "array.%s() takes no arguments (%d given)", name, len(args))
		}
		return nil
	}
	oneArg := func(name string, args []Value) error {
		if len(args) != 1 {
			return raise("TypeError", "array.%s() takes exactly one argument (%d given)", name, len(args))
		}
		return nil
	}
	ioKw(cls, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		c, rest := args[0], args[1:]
		if len(kwn) > 0 {
			ci, _ := r.lookup(c, "__init__")
			oi, _ := r.lookup(typeValue(tyObject), "__init__")
			if c == r.hostClasses[cls] || ci == oi {
				return Value{}, raise("TypeError", "array.array() takes no keyword arguments")
			}
		}
		if len(rest) < 1 || len(rest) > 2 {
			how, n := "at least", 1
			if len(rest) > 2 {
				how, n = "at most", 2
			}
			return Value{}, raise("TypeError", "array() takes %s %d argument%s (%d given)", how, n, plural(n), len(rest))
		}
		tc := r.unwrap(rest[0])
		if tc.Kind != value.KindString || runeCount(r.m.ReadString(mem.Ref(tc.Payload))) != 1 {
			return Value{}, raise("TypeError", "array() argument 1 must be a unicode character, not %s", r.typeName(rest[0]))
		}
		code := runes(r.m.ReadString(mem.Ref(tc.Payload)))[0]
		var d *arrayDescr
		if code < 128 {
			d = r.arrayDescrOf(byte(code))
		}
		if d == nil {
			return Value{}, raise("ValueError", "bad typecode (must be b, B, u, h, H, i, I, l, L, q, Q, f or d)")
		}
		if len(rest) == 1 {
			return r.newArray(c, d, "")
		}
		init := rest[1]
		u := r.unwrap(init)
		switch {
		case u.Kind == value.KindString && d.code != 'u':
			return Value{}, raise("TypeError", "cannot use a str to initialize an array with typecode '%c'", d.code)
		case u.Kind == value.KindString:
			return r.newArray(c, d, r.arrayUnicode(d, r.m.ReadString(mem.Ref(u.Payload))))
		case r.isArray(init):
			_, id, _ := r.arraySelf(init, "__new__")
			if id.code == 'u' && d.code != 'u' {
				return Value{}, raise("TypeError", "cannot use a unicode array to initialize an array with typecode '%c'", d.code)
			}
		case isBytesLike(u):
			data := r.bytesOf(u)
			if len(data)%d.size != 0 {
				return Value{}, raise("ValueError", "bytes length not a multiple of item size")
			}
			return r.newArray(c, d, data)
		}
		if u.Kind == model.KList || u.Kind == model.KTuple || r.isArray(init) {
			xs, err := r.items(init)
			if err != nil {
				return Value{}, err
			}
			data, err := r.arrayItems(d, xs)
			if err != nil {
				return Value{}, err
			}
			return r.newArray(c, d, data)
		}
		a, err := r.newArray(c, d, "")
		if err != nil {
			return Value{}, err
		}
		r.hold(a)
		st, _, _ := r.arraySelf(a, "__new__")
		return a, r.arrayExtendIter(st, d, init)
	})
	meth("append", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("append", args); err != nil {
			return Value{}, err
		}
		item, err := r.arrayItem(d, args[0])
		if err != nil {
			return Value{}, err
		}
		return None, r.arrayResize(st, d, r.arrayBytes(st)+string(item))
	})
	meth("buffer_info", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := noArgs("buffer_info", args); err != nil {
			return Value{}, err
		}
		data := r.baData(mem.Ref(r.arrayStore(st).Payload))
		return r.newTuple([]Value{Int(int64(data) + value.ABDataOff), Int(int64(r.arrayLen(st, d)))})
	})
	meth("byteswap", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := noArgs("byteswap", args); err != nil {
			return Value{}, err
		}
		b := []byte(r.arrayBytes(st))
		for i := 0; i+d.size <= len(b); i += d.size {
			for j, k := i, i+d.size-1; j < k; j, k = j+1, k-1 {
				b[j], b[k] = b[k], b[j]
			}
		}
		return None, r.baWriteAt(mem.Ref(r.arrayStore(st).Payload), 0, b)
	})
	arrayCopy := func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		return r.newArray(r.hostClasses[cls], d, r.arrayBytes(st))
	}
	meth("__copy__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := noArgs("__copy__", args); err != nil {
			return Value{}, err
		}
		return arrayCopy(r, self, st, d, args)
	})
	meth("__deepcopy__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("__deepcopy__", args); err != nil {
			return Value{}, err
		}
		return arrayCopy(r, self, st, d, args)
	})
	meth("count", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("count", args); err != nil {
			return Value{}, err
		}
		count := 0
		for i := 0; i < r.arrayLen(st, d); i++ {
			x, err := r.arrayGet(d, r.arrayBytes(st), i)
			if err != nil {
				return Value{}, err
			}
			eq, err := r.equal(x, args[0])
			if err != nil {
				return Value{}, err
			}
			if eq {
				count++
			}
		}
		return Int(int64(count)), nil
	})
	clinicMeth("extend", 1, func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		return None, r.arrayExtend(st, d, args[0])
	})
	meth("frombytes", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("frombytes", args); err != nil {
			return Value{}, err
		}
		data, err := r.simpleBuffer(args[0])
		if err != nil {
			return Value{}, err
		}
		if len(data)%d.size != 0 {
			return Value{}, raise("ValueError", "bytes length not a multiple of item size")
		}
		return None, r.arrayResize(st, d, r.arrayBytes(st)+data)
	})
	clinicMeth("fromfile", 2, func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		n, err := r.clinicSsize(args[1])
		if err != nil {
			return Value{}, err
		}
		if n < 0 {
			return Value{}, raise("ValueError", "negative count")
		}
		if n > r.opts.MemCap/d.size {
			return Value{}, raise("MemoryError", "")
		}
		b, err := r.callMethod(args[0], "read", Int(int64(n*d.size)))
		if err != nil {
			return Value{}, err
		}
		if b.Kind != model.KBytes {
			return Value{}, raise("TypeError", "read() didn't return bytes")
		}
		data := r.bytesOf(b)
		if len(data)%d.size != 0 {
			return Value{}, raise("ValueError", "bytes length not a multiple of item size")
		}
		if err := r.arrayResize(st, d, r.arrayBytes(st)+data); err != nil {
			return Value{}, err
		}
		if len(data) != n*d.size {
			return Value{}, raise("EOFError", "read() didn't return enough bytes")
		}
		return None, nil
	})
	meth("fromlist", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("fromlist", args); err != nil {
			return Value{}, err
		}
		if args[0].Kind != model.KList {
			return Value{}, raise("TypeError", "arg must be list")
		}
		data, err := r.arrayItems(d, r.listVals(mem.Ref(args[0].Payload)))
		if err != nil {
			return Value{}, err
		}
		return None, r.arrayResize(st, d, r.arrayBytes(st)+data)
	})
	meth("fromunicode", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("fromunicode", args); err != nil {
			return Value{}, err
		}
		u := r.unwrap(args[0])
		if u.Kind != value.KindString {
			return Value{}, raise("TypeError", "fromunicode() argument must be str, not %s", r.typeName(args[0]))
		}
		if d.code != 'u' {
			return Value{}, raise("ValueError", "fromunicode() may only be called on unicode type arrays")
		}
		return None, r.arrayResize(st, d, r.arrayBytes(st)+r.arrayUnicode(d, r.m.ReadString(mem.Ref(u.Payload))))
	})
	meth("index", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if len(args) < 1 || len(args) > 3 {
			return Value{}, checkPositional("index", len(args), 1, 3)
		}
		n := r.arrayLen(st, d)
		start, stop := 0, math.MaxInt
		var err error
		if len(args) > 1 {
			if start, err = r.sliceIndexNotNone(args[1]); err != nil {
				return Value{}, err
			}
		}
		if len(args) > 2 {
			if stop, err = r.sliceIndexNotNone(args[2]); err != nil {
				return Value{}, err
			}
		}
		if start < 0 {
			start = max(start+n, 0)
		}
		if stop < 0 {
			stop = max(stop+n, 0)
		}
		for i := start; i < min(stop, r.arrayLen(st, d)); i++ {
			x, err := r.arrayGet(d, r.arrayBytes(st), i)
			if err != nil {
				return Value{}, err
			}
			eq, err := r.equal(x, args[0])
			if err != nil {
				return Value{}, err
			}
			if eq {
				return Int(int64(i)), nil
			}
		}
		return Value{}, raise("ValueError", "array.index(x): x not in array")
	})
	meth("insert", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, checkPositional("insert", len(args), 2, 2)
		}
		i, err := r.clinicSsize(args[0])
		if err != nil {
			return Value{}, err
		}
		item, err := r.arrayItem(d, args[1])
		if err != nil {
			return Value{}, err
		}
		n := r.arrayLen(st, d)
		if i < 0 {
			i = max(i+n, 0)
		}
		i = min(i, n)
		data := r.arrayBytes(st)
		return None, r.arrayResize(st, d, data[:i*d.size]+string(item)+data[i*d.size:])
	})
	meth("pop", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if len(args) > 1 {
			return Value{}, checkPositional("pop", len(args), 0, 1)
		}
		i := -1
		if len(args) == 1 {
			var err error
			if i, err = r.clinicSsize(args[0]); err != nil {
				return Value{}, err
			}
		}
		n := r.arrayLen(st, d)
		if n == 0 {
			return Value{}, raise("IndexError", "pop from empty array")
		}
		if i < 0 {
			i += n
		}
		if i < 0 || i >= n {
			return Value{}, raise("IndexError", "pop index out of range")
		}
		data := r.arrayBytes(st)
		x, err := r.arrayGet(d, data, i)
		if err != nil {
			return Value{}, err
		}
		r.hold(x)
		return x, r.arrayResize(st, d, data[:i*d.size]+data[(i+1)*d.size:])
	})
	clinicMeth("__reduce_ex__", 1, func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, pa []Value) (Value, error) {
		args := []Value{self, pa[0]}
		if !isIntLike(r.unwrap(args[1])) {
			return Value{}, raise("TypeError", "__reduce_ex__ argument should be an integer")
		}
		dict, err := r.getAttr(self, "__dict__")
		switch {
		case err != nil && !r.errIs(err, "AttributeError"):
			return Value{}, err
		case err != nil:
			dict = None
		}
		r.hold(dict)
		tc, err := r.newStr(string(rune(d.code)))
		if err != nil {
			return Value{}, err
		}
		r.hold(tc)
		if p := r.bigOf(r.unwrap(args[1])); p.Cmp(big.NewInt(3)) < 0 {
			xs := make([]Value, r.arrayLen(st, d))
			for i := range xs {
				if xs[i], err = r.arrayGet(d, r.arrayBytes(st), i); err != nil {
					return Value{}, err
				}
			}
			r.hold(xs...)
			l, err := r.newList(xs)
			if err != nil {
				return Value{}, err
			}
			r.hold(l)
			a, err := r.newTuple([]Value{tc, l})
			if err != nil {
				return Value{}, err
			}
			r.hold(a)
			return r.newTuple([]Value{r.classOf(args[0]), a, dict})
		}
		b, err := r.newBytes(r.arrayBytes(st))
		if err != nil {
			return Value{}, err
		}
		r.hold(b)
		mod, err := r.importModule("array")
		if err != nil {
			return Value{}, err
		}
		recon, err := r.getAttr(mod, "_array_reconstructor")
		if err != nil {
			return Value{}, err
		}
		r.hold(recon)
		a, err := r.newTuple([]Value{r.classOf(args[0]), tc, Int(int64(d.mfmt)), b})
		if err != nil {
			return Value{}, err
		}
		r.hold(a)
		return r.newTuple([]Value{recon, a, dict})
	})
	meth("remove", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("remove", args); err != nil {
			return Value{}, err
		}
		for i := 0; i < r.arrayLen(st, d); i++ {
			x, err := r.arrayGet(d, r.arrayBytes(st), i)
			if err != nil {
				return Value{}, err
			}
			eq, err := r.equal(x, args[0])
			if err != nil {
				return Value{}, err
			}
			if eq {
				data := r.arrayBytes(st)
				return None, r.arrayResize(st, d, data[:i*d.size]+data[(i+1)*d.size:])
			}
		}
		return Value{}, raise("ValueError", "array.remove(x): x not in array")
	})
	meth("reverse", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := noArgs("reverse", args); err != nil {
			return Value{}, err
		}
		data := r.arrayBytes(st)
		n := len(data) / d.size
		out := make([]byte, 0, len(data))
		for i := n - 1; i >= 0; i-- {
			out = append(out, data[i*d.size:(i+1)*d.size]...)
		}
		return None, r.baWriteAt(mem.Ref(r.arrayStore(st).Payload), 0, out)
	})
	meth("tobytes", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := noArgs("tobytes", args); err != nil {
			return Value{}, err
		}
		return r.newBytes(r.arrayBytes(st))
	})
	clinicMeth("tofile", 1, func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, a []Value) (Value, error) {
		args := []Value{self, a[0]}
		data := r.arrayBytes(st)
		const block = 64 * 1024
		for i := 0; i < len(data); i += block {
			b, err := r.newBytes(data[i:min(i+block, len(data))])
			if err != nil {
				return Value{}, err
			}
			if _, err := r.callMethod(args[1], "write", b); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	meth("tolist", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := noArgs("tolist", args); err != nil {
			return Value{}, err
		}
		xs := make([]Value, r.arrayLen(st, d))
		for i := range xs {
			var err error
			if xs[i], err = r.arrayGet(d, r.arrayBytes(st), i); err != nil {
				return Value{}, err
			}
			r.hold(xs[i])
		}
		return r.newList(xs)
	})
	meth("tounicode", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := noArgs("tounicode", args); err != nil {
			return Value{}, err
		}
		if d.code != 'u' {
			return Value{}, raise("ValueError", "tounicode() may only be called on unicode type arrays")
		}
		s, err := r.arrayTounicode(d, r.arrayBytes(st))
		if err != nil {
			return Value{}, err
		}
		return r.newStr(s)
	})
	meth("__sizeof__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := noArgs("__sizeof__", args); err != nil {
			return Value{}, err
		}
		return Int(int64(64 + r.ioInt(st, arAllocated)*d.size)), nil
	})
	ioDef(cls, "__class_getitem__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "array.__class_getitem__() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		return r.call(typeValue(tyGenericAlias), args)
	})
	ioDef(cls, "__buffer__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) > 0 {
			if _, _, err := r.arraySelf(args[0], "__buffer__"); err != nil {
				return Value{}, err
			}
		}
		if err := bufferWrapperArgs(args); err != nil {
			return Value{}, err
		}
		flags, err := r.bufferFlags(args[1])
		if err != nil {
			return Value{}, err
		}
		return r.exporterView(args[0], flags)
	})
	ioDef(cls, "__release_buffer__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) > 0 {
			if _, _, err := r.arraySelf(args[0], "__release_buffer__"); err != nil {
				return Value{}, err
			}
		}
		return r.releaseBuffer(args)
	})
	meth("__len__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		return Int(int64(r.arrayLen(st, d))), nil
	})
	meth("__iter__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		return r.ioNew(r.hostClasses["array.arrayiterator"], ioArrayIter, self, rawInt(0))
	})
	meth("__getitem__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("__getitem__", args); err != nil {
			return Value{}, err
		}
		n := r.arrayLen(st, d)
		if u := r.unwrap(args[0]); u.Kind == model.KSlice {
			start, _, step, length, err := r.arraySlice(args[0], n)
			if err != nil {
				return Value{}, err
			}
			data := r.arrayBytes(st)
			var b strings.Builder
			for k, i := 0, start; k < length; k, i = k+1, i+step {
				b.WriteString(data[i*d.size : (i+1)*d.size])
			}
			return r.newArray(r.hostClasses[cls], d, b.String())
		}
		i, err := r.arrayIndexArg(args[0], n)
		if err != nil {
			return Value{}, err
		}
		if i < 0 || i >= n {
			return Value{}, raise("IndexError", "array index out of range")
		}
		return r.arrayGet(d, r.arrayBytes(st), i)
	})
	ioDef(cls, "__setitem__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 3 {
			return Value{}, raise("TypeError", "expected 2 arguments, got %d", max(len(args)-1, 0))
		}
		st, d, err := r.arraySelf(args[0], "__setitem__")
		if err != nil {
			return Value{}, err
		}
		return None, r.arraySetItem(st, d, args[1], args[2], false)
	})
	meth("__delitem__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("__delitem__", args); err != nil {
			return Value{}, err
		}
		return None, r.arraySetItem(st, d, args[0], Value{}, true)
	})
	meth("__contains__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("__contains__", args); err != nil {
			return Value{}, err
		}
		for i := 0; i < r.arrayLen(st, d); i++ {
			x, err := r.arrayGet(d, r.arrayBytes(st), i)
			if err != nil {
				return Value{}, err
			}
			if eq, err := r.equal(x, args[0]); err != nil || eq {
				return Bool(eq), err
			}
		}
		return Bool(false), nil
	})
	meth("__add__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("__add__", args); err != nil {
			return Value{}, err
		}
		if !r.isArray(args[0]) {
			return Value{}, raise("TypeError", "can only append array (not \"%s\") to array", r.typeName(args[0]))
		}
		ost, od, _ := r.arraySelf(args[0], "__add__")
		if od.code != d.code {
			return Value{}, raise("TypeError", "bad argument type for built-in operation")
		}
		return r.newArray(r.hostClasses[cls], d, r.arrayBytes(st)+r.arrayBytes(ost))
	})
	repeat := func(r *Runtime, d *arrayDescr, data string, count Value) (string, error) {
		n, err := r.repeatCount(count)
		if err != nil {
			return "", err
		}
		if n <= 0 || len(data) == 0 {
			return "", nil
		}
		if n > r.opts.MemCap/len(data) {
			return "", raise("MemoryError", "")
		}
		return strings.Repeat(data, n), nil
	}
	for _, name := range []string{"__mul__", "__rmul__"} {
		meth(name, func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
			if err := oneArg(name, args); err != nil {
				return Value{}, err
			}
			data, err := repeat(r, d, r.arrayBytes(st), args[0])
			if err != nil {
				return Value{}, err
			}
			return r.newArray(r.hostClasses[cls], d, data)
		})
	}
	meth("__iadd__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("__iadd__", args); err != nil {
			return Value{}, err
		}
		if !r.isArray(args[0]) {
			return Value{}, raise("TypeError", "can only extend array with array (not \"%s\")", r.typeName(args[0]))
		}
		return self, r.arrayExtend(st, d, args[0])
	})
	meth("__imul__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		if err := oneArg("__imul__", args); err != nil {
			return Value{}, err
		}
		data, err := repeat(r, d, r.arrayBytes(st), args[0])
		if err != nil {
			return Value{}, err
		}
		return self, r.arrayResize(st, d, data)
	})
	for _, c := range []struct {
		name string
		op   bytecode.Op
	}{{"__lt__", bytecode.OpPyLt}, {"__le__", bytecode.OpPyLe}, {"__eq__", bytecode.OpPyEq}, {"__ne__", bytecode.OpPyNe},
		{"__gt__", bytecode.OpPyGt}, {"__ge__", bytecode.OpPyGe}} {
		meth(c.name, func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
			if err := oneArg(c.name, args); err != nil {
				return Value{}, err
			}
			return r.arrayCompare(st, d, args[0], c.op)
		})
	}
	meth("__repr__", func(r *Runtime, self Value, st mem.Ref, d *arrayDescr, args []Value) (Value, error) {
		name := r.className(r.classOf(self))
		data := r.arrayBytes(st)
		if len(data) == 0 {
			return r.newStr(name + "('" + string(rune(d.code)) + "')")
		}
		var inner Value
		var err error
		if d.code == 'u' {
			var s string
			if s, err = r.arrayTounicode(d, data); err == nil {
				inner, err = r.newStr(s)
			}
		} else {
			xs := make([]Value, len(data)/d.size)
			for i := range xs {
				if xs[i], err = r.arrayGet(d, data, i); err != nil {
					return Value{}, err
				}
				r.hold(xs[i])
			}
			inner, err = r.newList(xs)
		}
		if err != nil {
			return Value{}, err
		}
		s, err := r.toRepr(inner)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(name + "('" + string(rune(d.code)) + "', " + s + ")")
	})
	markSeqSlots(cls, "__add__", "__mul__", "__rmul__", "__iadd__", "__imul__")
	ioProp(cls, "itemsize", func(r *Runtime, self Value) (Value, error) {
		_, d, err := r.arraySelf(self, "itemsize")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(d.size)), nil
	})
	ioProp(cls, "typecode", func(r *Runtime, self Value) (Value, error) {
		_, d, err := r.arraySelf(self, "typecode")
		if err != nil {
			return Value{}, err
		}
		return r.newStr(string(rune(d.code)))
	})

	it := "array.arrayiterator"
	itSelf := func(r *Runtime, v Value, method string) (mem.Ref, error) {
		if st, k, ok := r.ioKind(v); ok && k == ioArrayIter {
			return st, nil
		}
		return 0, raise("TypeError", "descriptor '%s' for 'array.arrayiterator' objects doesn't apply to a '%s' object", method, r.typeName(v))
	}
	ioDef(it, "__iter__", func(r *Runtime, args []Value) (Value, error) { return args[0], nil })
	ioDef(it, "__next__", func(r *Runtime, args []Value) (Value, error) {
		st, err := itSelf(r, args[0], "__next__")
		if err != nil {
			return Value{}, err
		}
		a := r.ioField(st, 0)
		if a.Kind == model.KNone {
			return Value{}, raise("StopIteration", "")
		}
		ast, d, err := r.arraySelf(a, "__next__")
		if err != nil {
			return Value{}, err
		}
		i := r.ioInt(st, 1)
		if i < r.arrayLen(ast, d) {
			r.ioSetInt(st, 1, i+1)
			return r.arrayGet(d, r.arrayBytes(ast), i)
		}
		r.ioSetField(st, 0, None)
		return Value{}, raise("StopIteration", "")
	})
	ioKw(it, "__reduce__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "unbound method arrayiterator.__reduce__() needs an argument")
		}
		st, err := itSelf(r, args[0], "__reduce__")
		if err != nil {
			return Value{}, err
		}
		if len(args) > 1 || len(kwn) > 0 {
			return Value{}, raise("TypeError", "__reduce__() takes no arguments")
		}
		fn := Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["iter"])}
		a := r.ioField(st, 0)
		if a.Kind == model.KNone {
			empty, err := r.newTuple(nil)
			if err != nil {
				return Value{}, err
			}
			r.hold(empty)
			t, err := r.newTuple([]Value{empty})
			if err != nil {
				return Value{}, err
			}
			r.hold(t)
			return r.newTuple([]Value{fn, t})
		}
		t, err := r.newTuple([]Value{a})
		if err != nil {
			return Value{}, err
		}
		r.hold(t)
		return r.newTuple([]Value{fn, t, Int(int64(r.ioInt(st, 1)))})
	})
	ioDef(it, "__setstate__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "arrayiterator.__setstate__() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		st, err := itSelf(r, args[0], "__setstate__")
		if err != nil {
			return Value{}, err
		}
		u := r.unwrap(args[1])
		if !isIntLike(u) {
			return Value{}, raise("TypeError", "an integer is required")
		}
		b := r.bigOf(u)
		i := 0
		if b.Sign() > 0 {
			i = math.MaxInt
			if b.IsInt64() {
				i = int(b.Int64())
			}
		}
		if a := r.ioField(st, 0); a.Kind != model.KNone {
			ast, d, err := r.arraySelf(a, "__setstate__")
			if err != nil {
				return Value{}, err
			}
			i = min(i, r.arrayLen(ast, d))
		}
		r.ioSetInt(st, 1, i)
		return None, nil
	})

	modFn("array", "_array_reconstructor", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 4 {
			return Value{}, checkPositional("_array_reconstructor", len(args), 4, 4)
		}
		atype := args[0]
		if !isClass(atype) {
			return Value{}, raise("TypeError", "first argument must be a type object, not %s", r.typeName(atype))
		}
		if !r.isSubclass(atype, r.hostClasses[cls]) {
			return Value{}, raise("TypeError", "%s is not a subtype of array.array", r.tpName(atype))
		}
		tc := r.unwrap(args[1])
		if tc.Kind != value.KindString || runeCount(r.m.ReadString(mem.Ref(tc.Payload))) != 1 {
			return Value{}, raise("TypeError", "_array_reconstructor() argument 2 must be a unicode character, not %s", r.typeName(args[1]))
		}
		code := runes(r.m.ReadString(mem.Ref(tc.Payload)))[0]
		var d *arrayDescr
		if code < 128 {
			d = r.arrayDescrOf(byte(code))
		}
		if d == nil {
			return Value{}, raise("ValueError", "second argument must be a valid type code")
		}
		mf, err := r.clinicInt(args[2])
		if err != nil {
			return Value{}, err
		}
		if mf < mfUint8 || mf > mfUTF32BE {
			return Value{}, raise("ValueError", "third argument must be a valid machine format code.")
		}
		if args[3].Kind != model.KBytes {
			return Value{}, raise("TypeError", "fourth argument should be bytes, not %s", r.typeName(args[3]))
		}
		items := r.bytesOf(args[3])
		if mf == d.mfmt {
			return r.call(atype, []Value{args[1], args[3]})
		}
		size := mformatSize(mf)
		if len(items)%size != 0 {
			return Value{}, raise("ValueError", "string length not a multiple of item size")
		}
		var conv Value
		switch {
		case mf == mfFloatLE || mf == mfFloatBE || mf == mfDoubleLE || mf == mfDoubleBE:
			order := binary.ByteOrder(binary.LittleEndian)
			if mf == mfFloatBE || mf == mfDoubleBE {
				order = binary.BigEndian
			}
			xs := make([]Value, len(items)/size)
			for i := range xs {
				b := []byte(items[i*size:])
				if size == 4 {
					xs[i] = Float(float64(math.Float32frombits(order.Uint32(b))))
				} else {
					xs[i] = Float(math.Float64frombits(order.Uint64(b)))
				}
			}
			if conv, err = r.newList(xs); err != nil {
				return Value{}, err
			}
		case mf >= mfUTF16LE:
			enc := map[int]string{mfUTF16LE: "utf-16-le", mfUTF16BE: "utf-16-be", mfUTF32LE: "utf-32-le", mfUTF32BE: "utf-32-be"}[mf]
			e, err := r.newStr(enc)
			if err != nil {
				return Value{}, err
			}
			if conv, err = r.callMethod(args[3], "decode", e); err != nil {
				return Value{}, err
			}
		default:
			signed := mf == mfInt8 || mf >= mfInt16LE && mf <= mfInt16BE || mf == mfInt32LE || mf == mfInt32BE || mf == mfInt64LE || mf == mfInt64BE
			be := mf > mfInt8 && (mf-mfUint16LE)%2 == 1
			ds := r.arrayDescrList()
			for i := range ds {
				ad := &ds[i]
				if (ad.kind == akInt || ad.kind == akUint) && ad.size == size && (ad.kind == akInt) == signed {
					d = ad
				}
			}
			xs := make([]Value, len(items)/size)
			for i := range xs {
				b := []byte(items[i*size : (i+1)*size])
				if be {
					for j, k := 0, len(b)-1; j < k; j, k = j+1, k-1 {
						b[j], b[k] = b[k], b[j]
					}
				}
				var u uint64
				for j := len(b) - 1; j >= 0; j-- {
					u = u<<8 | uint64(b[j])
				}
				if signed {
					shift := 64 - 8*size
					xs[i], err = r.newBigInt64(int64(u<<shift) >> shift)
				} else {
					xs[i], err = r.newUint64(u)
				}
				if err != nil {
					return Value{}, err
				}
				r.hold(xs[i])
			}
			if conv, err = r.newList(xs); err != nil {
				return Value{}, err
			}
		}
		r.hold(conv)
		tcv, err := r.newStr(string(rune(d.code)))
		if err != nil {
			return Value{}, err
		}
		return r.call(atype, []Value{tcv, conv})
	})

	spec("array").consts = func(r *Runtime) ([]moduleConst, error) {
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		for _, c := range []string{"array", "arrayiterator"} {
			full := "array." + c
			members := ioMembers[full]
			var extra []moduleConst
			for i, m := range members {
				if m.name == "__class_getitem__" {
					cm, err := r.newDesc(descClass, Value{Kind: model.KBuiltin, Payload: uint64(m.id)}, None, None)
					if err != nil {
						return nil, err
					}
					r.hold(cm)
					extra = append(extra, moduleConst{"__class_getitem__", cm})
					members = append(members[:i:i], members[i+1:]...)
					break
				}
			}
			if c == "array" {
				extra = append(extra, moduleConst{"__hash__", None})
			}
			k, err := r.goClass("array", c, typeValue(tyObject), members, extra...)
			if err != nil {
				return nil, err
			}
			r.hold(k)
			if err := r.addNativeAttrs(k, ioPropIDs[full]); err != nil {
				return nil, err
			}
			r.forever(k)
			r.hostClasses[full] = k
			if err := r.markNative(k); err != nil {
				return nil, err
			}
			if err := r.markNoDict(k); err != nil {
				return nil, err
			}
			if c == "array" {
				if err := r.markWeakList(k); err != nil {
					return nil, err
				}
			}
			if c == "arrayiterator" {
				r.markFinal(k, full)
				r.markNoNew(k)
			}
		}
		tc, err := r.newStr("bBuhHiIlLqQfd")
		if err != nil {
			return nil, err
		}
		r.hold(tc)
		a := r.hostClasses[cls]
		abc, err := r.importModule("collections.abc")
		if err != nil {
			return nil, err
		}
		seq, err := r.getAttr(abc, "MutableSequence")
		if err != nil {
			return nil, err
		}
		if _, err := r.callMethod(seq, "register", a); err != nil {
			return nil, err
		}
		return []moduleConst{{"array", a}, {"ArrayType", a}, {"typecodes", tc}}, nil
	}
}

// arrayExtend is array_do_extend: an array of the same typecode, or any iterable item by item.
func (r *Runtime) arrayExtend(st mem.Ref, d *arrayDescr, v Value) error {
	if r.isArray(v) {
		ost, od, _ := r.arraySelf(v, "extend")
		if od.code != d.code {
			return raise("TypeError", "can only extend with array of same kind")
		}
		return r.arrayResize(st, d, r.arrayBytes(st)+r.arrayBytes(ost))
	}
	return r.arrayExtendIter(st, d, v)
}

func (r *Runtime) arraySlice(s Value, n int) (start, stop, step, length int, err error) {
	lo, hi, st := r.sliceParts(r.unwrap(s))
	a, b, c, l, err := r.sliceIndices(lo, hi, st, n)
	return int(a), int(b), int(c), l, err
}

// arraySetItem is array_ass_subscr: an index or a slice set to a value, or deleted.
func (r *Runtime) arraySetItem(st mem.Ref, d *arrayDescr, key, v Value, del bool) error {
	n := r.arrayLen(st, d)
	data := r.arrayBytes(st)
	if u := r.unwrap(key); u.Kind != model.KSlice {
		i, err := r.arrayIndexArg(key, n)
		if err != nil {
			return err
		}
		if i < 0 || i >= n {
			return raise("IndexError", "array assignment index out of range")
		}
		if del {
			return r.arrayResize(st, d, data[:i*d.size]+data[(i+1)*d.size:])
		}
		item, err := r.arrayItem(d, v)
		if err != nil {
			return err
		}
		return r.baWriteAt(mem.Ref(r.arrayStore(st).Payload), i*d.size, item)
	}
	start, stop, step, length, err := r.arraySlice(key, n)
	if err != nil {
		return err
	}
	var other string
	if !del {
		if !r.isArray(v) {
			return raise("TypeError", "can only assign array (not \"%s\") to array slice", r.typeName(v))
		}
		ost, od, _ := r.arraySelf(v, "__setitem__")
		if od.code != d.code {
			return raise("TypeError", "bad argument type for built-in operation")
		}
		other = r.arrayBytes(ost)
	}
	// Issue #4509: a deletion, or an assignment that changes the size, fails before it modifies.
	if del || len(other)/d.size != length {
		if err := r.arrayExportCheck(st); err != nil {
			return err
		}
	}
	if step == 1 {
		if stop < start {
			stop = start
		}
		return r.arrayResize(st, d, data[:start*d.size]+other+data[stop*d.size:])
	}
	if del {
		gone := make([]bool, n)
		for k, i := 0, start; k < length; k, i = k+1, i+step {
			gone[i] = true
		}
		keep := make([]byte, 0, len(data))
		for i := range n {
			if !gone[i] {
				keep = append(keep, data[i*d.size:(i+1)*d.size]...)
			}
		}
		return r.arrayResize(st, d, string(keep))
	}
	if len(other)/d.size != length {
		return raise("ValueError", "attempt to assign array of size %d to extended slice of size %d", len(other)/d.size, length)
	}
	b := []byte(data)
	for k, i := 0, start; k < length; k, i = k+1, i+step {
		copy(b[i*d.size:], other[k*d.size:(k+1)*d.size])
	}
	return r.baWriteAt(mem.Ref(r.arrayStore(st).Payload), 0, b)
}

// arrayCompare is array_richcompare.
func (r *Runtime) arrayCompare(st mem.Ref, d *arrayDescr, w Value, op bytecode.Op) (Value, error) {
	if !r.isArray(w) {
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	}
	wst, wd, _ := r.arraySelf(w, "compare")
	vn, wn := r.arrayLen(st, d), r.arrayLen(wst, wd)
	if vn != wn && (op == bytecode.OpPyEq || op == bytecode.OpPyNe) {
		return Bool(op == bytecode.OpPyNe), nil
	}
	i := 0
	for ; i < vn && i < wn; i++ {
		x, err := r.arrayGet(d, r.arrayBytes(st), i)
		if err != nil {
			return Value{}, err
		}
		r.hold(x)
		y, err := r.arrayGet(wd, r.arrayBytes(wst), i)
		if err != nil {
			return Value{}, err
		}
		r.hold(y)
		eq, err := r.equal(x, y)
		if err != nil {
			return Value{}, err
		}
		if !eq {
			if op == bytecode.OpPyEq {
				return Bool(false), nil
			}
			if op == bytecode.OpPyNe {
				return Bool(true), nil
			}
			res, err := r.compare(op, x, y)
			return Bool(res), err
		}
	}
	var res bool
	switch op {
	case bytecode.OpPyLt:
		res = vn < wn
	case bytecode.OpPyLe:
		res = vn <= wn
	case bytecode.OpPyEq:
		res = vn == wn
	case bytecode.OpPyNe:
		res = vn != wn
	case bytecode.OpPyGt:
		res = vn > wn
	case bytecode.OpPyGe:
		res = vn >= wn
	}
	return Bool(res), nil
}

func init() { lazyInits = append(lazyInits, lazyInit2) }
