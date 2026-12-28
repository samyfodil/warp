package runtime

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	"runtime"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _struct is docs/56 §7.70, a port of CPython 3.12's Modules/_struct.c: the formats (a byte-order
// prefix only as the first character, native sizes and alignment or standard ones), CPython's
// errors (struct.error, OverflowError for a float that does not fit), the Struct type and the
// module functions over a cache of parsed formats, and unpack_iterator. CPython's struct.py runs
// over it.

type structCode struct {
	code       byte
	count      int // the repeat count; a string's length for 's' and 'p'
	size       int // one item's size
	offset     int
	signed     bool
	floatLike  bool
	native     bool
	little     bool
	standardFL bool // a standard 'f', whose overflow raises
}

type structFormat struct {
	codes []structCode
	size  int
	nvals int // the values pack takes
}

// nativeLong is C long's size: 4 on Windows, 8 elsewhere (warp's hosts are 64-bit).
var nativeLong = map[bool]int{true: 4, false: 8}[runtime.GOOS == "windows"]

func structSize(c byte, native bool) (int, bool) {
	switch c {
	case 'x', 'c', 'b', 'B', '?', 's', 'p':
		return 1, true
	case 'h', 'H', 'e':
		return 2, true
	case 'i', 'I', 'f':
		return 4, true
	case 'l', 'L':
		if native {
			return nativeLong, true
		}
		return 4, true
	case 'q', 'Q', 'd':
		return 8, true
	case 'n', 'N', 'P':
		return 8, native
	}
	return 0, false
}

// parseStructFormat is prepare_s.
func (r *Runtime) parseStructFormat(f string) (*structFormat, error) {
	native, little := true, true
	if f != "" {
		switch f[0] {
		case '@':
			f = f[1:]
		case '=', '<':
			native, f = false, f[1:]
		case '>', '!':
			native, little, f = false, false, f[1:]
		}
	}
	sf := &structFormat{}
	tooLong := func() error { return r.structError("total struct size too long") }
	for i := 0; i < len(f); i++ {
		c := f[i]
		if c == ' ' || c >= '\t' && c <= '\r' {
			continue
		}
		num := 1
		if c >= '0' && c <= '9' {
			num = int(c - '0')
			for i++; i < len(f) && f[i] >= '0' && f[i] <= '9'; i++ {
				d := int(f[i] - '0')
				if num > (math.MaxInt64-d)/10 {
					return nil, tooLong()
				}
				num = num*10 + d
			}
			if i >= len(f) {
				return nil, r.structError("repeat count given without format specifier")
			}
			c = f[i]
		}
		size, ok := structSize(c, native)
		if !ok {
			return nil, r.structError("bad char in struct format")
		}
		if native && size > 1 && c != 's' && c != 'p' {
			if pad := sf.size % size; pad != 0 {
				sf.size += size - pad
			}
		}
		if num > (math.MaxInt64-sf.size)/size {
			return nil, tooLong()
		}
		code := structCode{code: c, count: num, size: size, offset: sf.size, native: native, little: little,
			signed:    c == 'b' || c == 'h' || c == 'i' || c == 'l' || c == 'q' || c == 'n',
			floatLike: c == 'e' || c == 'f' || c == 'd', standardFL: !native && c == 'f'}
		if c == 's' || c == 'p' {
			code.size = num
		}
		sf.size += num * size
		switch c {
		case 'x':
		case 's', 'p':
			sf.nvals++
			sf.codes = append(sf.codes, code)
		default:
			sf.nvals += num
			sf.codes = append(sf.codes, code)
		}
	}
	return sf, nil
}

// structErr is a struct.error before it reaches Python: the module's functions raise it as
// struct.error (structRaise), memoryview as its own TypeError or ValueError. isRange marks an
// integer out of the format's range.
type structErr struct {
	msg     string
	isRange bool
}

func (e *structErr) Error() string { return e.msg }

func (r *Runtime) structError(format string, a ...any) error {
	return &structErr{msg: fmt.Sprintf(format, a...)}
}

// structRaise turns a structErr into struct.error.
func (r *Runtime) structRaise(err error) error {
	se, ok := err.(*structErr)
	if !ok {
		return err
	}
	if cerr := r.structClasses(); cerr != nil {
		return cerr
	}
	msg, nerr := r.newStr(se.msg)
	if nerr != nil {
		return nerr
	}
	exc, cerr := r.call(r.hostClasses["_struct.error"], []Value{msg})
	if cerr != nil {
		return cerr
	}
	return r.excError(exc)
}

// structClasses makes the module's classes at first use.
func (r *Runtime) structClasses() error {
	if _, ok := r.hostClasses["_struct.error"]; ok {
		return nil
	}
	_, err := r.importModule("_struct")
	return err
}

// structFormatOf is the parsed format a str or bytes names, through the module's cache.
func (r *Runtime) structFormatOf(v Value) (*structFormat, string, error) {
	if err := r.structClasses(); err != nil {
		return nil, "", err
	}
	var f string
	switch u := r.unwrap(v); {
	case u.Kind == value.KindString:
		f = r.m.ReadString(mem.Ref(u.Payload))
		// The format is encoded as ASCII, as cache_struct_converter's PyUnicode_AsASCIIString does.
		rs := []rune(f)
		for i, c := range rs {
			if c >= 0x80 {
				end := i + 1
				for end < len(rs) && rs[end] >= 0x80 {
					end++
				}
				return nil, "", r.uniErr(&codecError{kind: "encode", encoding: "ascii", object: f, start: i, end: end, reason: "ordinal not in range(128)"})
			}
		}
	case u.Kind == model.KBytes:
		f = r.bytesOf(u)
	default:
		return nil, "", raise("TypeError", "Struct() argument 1 must be a str or bytes object, not %s", r.typeName(v))
	}
	sf, err := r.structParsed(f)
	return sf, f, err
}

// structParsed is format f parsed, through the cache (memoryview's formats share it).
func (r *Runtime) structParsed(f string) (*structFormat, error) {
	if sf, ok := r.structCache[f]; ok {
		return sf, nil
	}
	sf, err := r.parseStructFormat(f)
	if err != nil {
		return nil, err
	}
	if r.structCache == nil || len(r.structCache) >= 100 {
		r.structCache = map[string]*structFormat{}
	}
	r.structCache[f] = sf
	return sf, nil
}

// structInt is get_pylong: an int, or what __index__ gives.
func (r *Runtime) structInt(v Value) (*big.Int, error) {
	u := r.unwrap(v)
	if isIntLike(u) {
		return r.intOf(u), nil
	}
	if _, ok := r.special(v, "__index__"); ok {
		iv, err := r.toIndex(v)
		if err != nil {
			return nil, err
		}
		return r.intOf(iv), nil
	}
	return nil, r.structError("required argument is not an integer")
}

// structRange is _range_error.
func (r *Runtime) structRange(c structCode) error {
	ulargest := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(8*c.size)), big.NewInt(1))
	if !c.signed {
		return &structErr{fmt.Sprintf("'%c' format requires 0 <= number <= %s", c.code, ulargest), true}
	}
	largest := new(big.Int).Rsh(ulargest, 1)
	return &structErr{fmt.Sprintf("'%c' format requires %s <= number <= %s", c.code, new(big.Int).Not(largest), largest), true}
}

func (c structCode) order() binary.ByteOrder {
	if c.little {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

// packOne packs v as one item of code c into buf.
func (r *Runtime) packOne(c structCode, buf []byte, v Value) error {
	order := c.order()
	switch {
	case c.code == 'c':
		if v.Kind != model.KBytes || len(r.bytesOf(v)) != 1 {
			return r.structError("char format requires a bytes object of length 1")
		}
		buf[0] = r.bytesOf(v)[0]
	case c.code == '?':
		t, err := r.truth(v)
		if err != nil {
			return err
		}
		buf[0] = byte(b2i(t))
	case c.floatLike:
		x, err := r.floatArg(v)
		if err != nil {
			if !r.errIs(err, "TypeError") {
				return err
			}
			return r.structError("required argument is not a float")
		}
		switch c.code {
		case 'e':
			h, ok := float16Bits(x)
			if !ok {
				return raise("OverflowError", "float too large to pack with e format")
			}
			order.PutUint16(buf, h)
		case 'f':
			y := float32(x)
			if c.standardFL && math.IsInf(float64(y), 0) && !math.IsInf(x, 0) {
				return raise("OverflowError", "float too large to pack with f format")
			}
			order.PutUint32(buf, math.Float32bits(y))
		default:
			order.PutUint64(buf, math.Float64bits(x))
		}
	default:
		n, err := r.structInt(v)
		if err != nil {
			return err
		}
		bits := uint(8 * c.size)
		lo, hi := big.NewInt(0), new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), bits), big.NewInt(1))
		if c.signed {
			hi = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), bits-1), big.NewInt(1))
			lo = new(big.Int).Neg(new(big.Int).Add(hi, big.NewInt(1)))
		}
		if c.code == 'P' {
			// PyLong_AsVoidPtr takes a negative value as a signed one.
			lo = new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 63))
		}
		if n.Cmp(lo) < 0 || n.Cmp(hi) > 0 {
			if c.code == 'P' {
				return r.structError("int too large to convert")
			}
			return r.structRange(c)
		}
		u := new(big.Int).Set(n)
		if u.Sign() < 0 {
			u.Add(u, new(big.Int).Lsh(big.NewInt(1), bits))
		}
		x := u.Uint64()
		switch c.size {
		case 1:
			buf[0] = byte(x)
		case 2:
			order.PutUint16(buf, uint16(x))
		case 4:
			order.PutUint32(buf, uint32(x))
		default:
			order.PutUint64(buf, x)
		}
	}
	return nil
}

// structPack is s_pack_internal: vals into a zeroed record of sf's size.
func (r *Runtime) structPack(sf *structFormat, vals []Value) ([]byte, error) {
	out := make([]byte, sf.size)
	vi := 0
	for _, c := range sf.codes {
		res := out[c.offset:]
		if c.code == 's' || c.code == 'p' {
			v := vals[vi]
			vi++
			if v.Kind != model.KBytes && v.Kind != model.KByteArray {
				return nil, r.structError("argument for '%c' must be a bytes object", c.code)
			}
			b := r.bytesOf(v)
			if c.code == 's' {
				copy(res[:c.size], b)
				continue
			}
			if c.size == 0 {
				continue
			}
			n := min(len(b), c.size-1)
			copy(res[1:c.size], b[:n])
			res[0] = byte(min(n, 255))
			continue
		}
		for k := 0; k < c.count; k++ {
			if err := r.packOne(c, res[k*c.size:(k+1)*c.size], vals[vi]); err != nil {
				return nil, err
			}
			vi++
		}
	}
	return out, nil
}

// structUnpack is s_unpack_internal over a buffer of sf's size.
func (r *Runtime) structUnpack(sf *structFormat, b []byte) (Value, error) {
	out := make([]Value, 0, sf.nvals)
	for _, c := range sf.codes {
		res := b[c.offset:]
		order := c.order()
		switch c.code {
		case 's':
			v, err := r.newBytes(string(res[:c.size]))
			if err != nil {
				return Value{}, err
			}
			r.hold(v)
			out = append(out, v)
			continue
		case 'p':
			n := 0
			if c.size > 0 {
				n = min(int(res[0]), c.size-1)
			}
			v, err := r.newBytes(string(res[min(1, c.size) : min(1, c.size)+n]))
			if err != nil {
				return Value{}, err
			}
			r.hold(v)
			out = append(out, v)
			continue
		}
		for k := 0; k < c.count; k++ {
			field := res[k*c.size : (k+1)*c.size]
			var v Value
			var err error
			switch c.code {
			case 'c':
				v, err = r.newBytes(string(field))
			case '?':
				v = Bool(field[0] != 0)
			case 'e':
				v = Float(float16Value(order.Uint16(field)))
			case 'f':
				v = Float(float64(math.Float32frombits(order.Uint32(field))))
			case 'd':
				v = Float(math.Float64frombits(order.Uint64(field)))
			default:
				var x uint64
				switch c.size {
				case 1:
					x = uint64(field[0])
				case 2:
					x = uint64(order.Uint16(field))
				case 4:
					x = uint64(order.Uint32(field))
				default:
					x = order.Uint64(field)
				}
				n := new(big.Int).SetUint64(x)
				if c.signed && x>>(8*uint(c.size)-1)&1 == 1 {
					n.Sub(n, new(big.Int).Lsh(big.NewInt(1), uint(8*c.size)))
				}
				v, err = r.newBig(n)
			}
			if err != nil {
				return Value{}, err
			}
			r.hold(v)
			out = append(out, v)
		}
	}
	return r.newTuple(out)
}

// structBufLen and structWriteAt are a writable buffer's size and a write into it.
func (r *Runtime) structWritable(v Value) (int, error) {
	u, err := r.bufferOf(v)
	if err != nil {
		return 0, err
	}
	u = r.unwrap(u)
	switch u.Kind {
	case model.KByteArray:
		return r.baLen(mem.Ref(u.Payload)), nil
	case model.KMemView:
		ro, err := r.getAttr(u, "readonly")
		if err != nil {
			return 0, err
		}
		if ro != Bool(true) {
			b, err := r.mvToBytes(u)
			return len(b), err
		}
	}
	return 0, raise("TypeError", "argument must be read-write bytes-like object, not %s", r.typeName(v))
}

func (r *Runtime) structWriteAt(v Value, off int, data []byte) error {
	u, err := r.bufferOf(v)
	if err != nil {
		return err
	}
	u = r.unwrap(u)
	if u.Kind == model.KByteArray {
		return r.baWriteAt(mem.Ref(u.Payload), off, data)
	}
	src, err := r.newBytes(string(data))
	if err != nil {
		return err
	}
	r.hold(src)
	sl, err := r.call(typeValue(tySlice), []Value{Int(int64(off)), Int(int64(off + len(data)))})
	if err != nil {
		return err
	}
	return r.setItem(u, sl, src)
}

// structOffset is an offset argument, PyNumber_AsSsize_t with IndexError.
func (r *Runtime) structOffset(v Value) (int, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n, ok := r.int64Of(iv)
	if !ok {
		return 0, raise("IndexError", "cannot fit 'int' into an index-sized integer")
	}
	return int(n), nil
}

func (r *Runtime) structPackInto(sf *structFormat, args []Value) (Value, error) {
	if len(args) != sf.nvals+2 {
		switch len(args) {
		case 0:
			return Value{}, r.structError("pack_into expected buffer argument")
		case 1:
			return Value{}, r.structError("pack_into expected offset argument")
		}
		return Value{}, r.structError("pack_into expected %d items for packing (got %d)", sf.nvals, len(args)-2)
	}
	blen, err := r.structWritable(args[0])
	if err != nil {
		return Value{}, err
	}
	off, err := r.structOffset(args[1])
	if err != nil {
		return Value{}, err
	}
	if off < 0 {
		if off+sf.size > 0 {
			return Value{}, r.structError("no space to pack %d bytes at offset %d", sf.size, off)
		}
		if off+blen < 0 {
			return Value{}, r.structError("offset %d out of range for %d-byte buffer", off, blen)
		}
		off += blen
	}
	if blen-off < sf.size {
		return Value{}, r.structError("pack_into requires a buffer of at least %d bytes for packing %d bytes at offset %d (actual buffer size is %d)",
			sf.size+off, sf.size, off, blen)
	}
	data, err := r.structPack(sf, args[2:])
	if err != nil {
		return Value{}, err
	}
	return None, r.structWriteAt(args[0], off, data)
}

func (r *Runtime) structUnpackFrom(sf *structFormat, buffer, offset Value) (Value, error) {
	b, err := r.ioBuffer(buffer, "")
	if err != nil {
		return Value{}, err
	}
	off := 0
	if offset.Kind != 0 {
		if off, err = r.structOffset(offset); err != nil {
			return Value{}, err
		}
	}
	if off < 0 {
		if off+len(b) < 0 {
			return Value{}, r.structError("offset %d out of range for %d-byte buffer", off, len(b))
		}
		off += len(b)
	}
	if len(b)-off < sf.size {
		return Value{}, r.structError("unpack_from requires a buffer of at least %d bytes for unpacking %d bytes at offset %d (actual buffer size is %d)",
			sf.size+off, sf.size, off, len(b))
	}
	return r.structUnpack(sf, b[off:off+sf.size])
}

func (r *Runtime) structUnpackExact(sf *structFormat, buffer Value) (Value, error) {
	b, err := r.ioBuffer(buffer, "")
	if err != nil {
		return Value{}, err
	}
	if len(b) != sf.size {
		return Value{}, r.structError("unpack requires a buffer of %d bytes", sf.size)
	}
	return r.structUnpack(sf, b)
}

// Record fields: a Struct's format (str) and size, after the kind; an unpack_iterator's format
// object, buffer and position.
const (
	stFormat = iota
	stSize
)

const (
	siStruct = iota
	siBuffer
	siPos
)

func (r *Runtime) structIterUnpack(sf *structFormat, fmtv, buffer Value) (Value, error) {
	b, err := r.ioBuffer(buffer, "")
	if err != nil {
		return Value{}, err
	}
	if sf.size == 0 {
		return Value{}, r.structError("cannot iteratively unpack with a struct of length 0")
	}
	if len(b)%sf.size != 0 {
		return Value{}, r.structError("iterative unpacking requires a buffer of a multiple of %d bytes", sf.size)
	}
	return r.ioNew(r.hostClasses["_struct.unpack_iterator"], ioStructIter, fmtv, buffer, rawInt(0))
}

// structSelf is a Struct method's parsed format; an uninitialized Struct has none.
func (r *Runtime) structSelf(self Value, method string) (*structFormat, Value, error) {
	st, err := r.ioState(self, ioStruct, method)
	if err != nil {
		return nil, Value{}, err
	}
	fv := r.ioField(st, stFormat)
	if fv.Kind == model.KNone {
		return &structFormat{nvals: -1, size: -1}, fv, nil
	}
	sf, _, err := r.structFormatOf(fv)
	return sf, fv, err
}

var structMembers, structIterMembers []member
var structAttrs []nativeAttr

func lazyInit94() {
	// Module functions take the format first: a str or bytes, parsed through the cache.
	fmtFn := func(name string, fn func(r *Runtime, sf *structFormat, fmtv Value, args []Value) (Value, error)) {
		modFn("_struct", name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) == 0 {
				switch name {
				case "pack", "pack_into":
					return Value{}, raise("TypeError", "missing format argument")
				case "calcsize":
					return Value{}, raise("TypeError", "_struct.calcsize() takes exactly one argument (0 given)")
				}
				return Value{}, raise("TypeError", "%s expected 2 arguments, got 0", name)
			}
			sf, _, err := r.structFormatOf(args[0])
			if err != nil {
				return Value{}, r.structRaise(err)
			}
			v, err := fn(r, sf, args[0], args[1:])
			return v, r.structRaise(err)
		})
	}
	fmtFn("calcsize", func(r *Runtime, sf *structFormat, fmtv Value, args []Value) (Value, error) {
		if len(args) != 0 {
			return Value{}, raise("TypeError", "_struct.calcsize() takes exactly one argument (%d given)", len(args)+1)
		}
		return Int(int64(sf.size)), nil
	})
	fmtFn("pack", func(r *Runtime, sf *structFormat, fmtv Value, args []Value) (Value, error) {
		if len(args) != sf.nvals {
			return Value{}, r.structError("pack expected %d items for packing (got %d)", sf.nvals, len(args))
		}
		b, err := r.structPack(sf, args)
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(string(b))
	})
	fmtFn("pack_into", func(r *Runtime, sf *structFormat, fmtv Value, args []Value) (Value, error) {
		return r.structPackInto(sf, args)
	})
	fmtFn("unpack", func(r *Runtime, sf *structFormat, fmtv Value, args []Value) (Value, error) {
		if len(args) != 1 {
			return Value{}, raise("TypeError", "unpack expected 2 arguments, got %d", len(args)+1)
		}
		return r.structUnpackExact(sf, args[0])
	})
	fmtFn("iter_unpack", func(r *Runtime, sf *structFormat, fmtv Value, args []Value) (Value, error) {
		if len(args) != 1 {
			return Value{}, raise("TypeError", "iter_unpack expected 2 arguments, got %d", len(args)+1)
		}
		return r.structIterUnpack(sf, fmtv, args[0])
	})
	unpackFrom := modFn("_struct", "unpack_from", nil)
	unpackFromKw := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "unpack_from() missing required argument 'format' (pos 1)")
		}
		buffer, offset, err := unpackFromArgs(args[1:], kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		sf, _, err := r.structFormatOf(args[0])
		if err != nil {
			return Value{}, r.structRaise(err)
		}
		v, err := r.structUnpackFrom(sf, buffer, offset)
		return v, r.structRaise(err)
	}
	builtins[unpackFrom].fn = func(r *Runtime, args []Value) (Value, error) { return unpackFromKw(r, args, nil, nil) }
	builtins[unpackFrom].kw = unpackFromKw
	modFn("_struct", "_clearcache", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_clearcache", args, 0, 0); err != nil {
			return Value{}, err
		}
		r.structCache = nil
		return None, nil
	})

	// Every Struct method raises struct.error for a structErr.
	raising := func(fn func(r *Runtime, args []Value) (Value, error)) func(r *Runtime, args []Value) (Value, error) {
		return func(r *Runtime, args []Value) (Value, error) {
			v, err := fn(r, args)
			return v, r.structRaise(err)
		}
	}
	raisingKw := func(fn func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error)) func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		return func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			v, err := fn(r, args, kwn, kwv)
			return v, r.structRaise(err)
		}
	}
	structMembers = []member{
		{"__new__", methodKw("__new__", raisingKw(func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 || !isClass(args[0]) {
				return Value{}, raise("TypeError", "Struct.__new__(X): X is not a type object")
			}
			return r.ioNew(args[0], ioStruct, None, rawInt(-1))
		}))},
		{"__init__", methodKw("__init__", raisingKw(func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			st, err := r.ioState(args[0], ioStruct, "__init__")
			if err != nil {
				return Value{}, err
			}
			f := Value{}
			if len(args) > 1 {
				f = args[1]
			}
			for i, k := range kwn {
				if k != "format" || f.Kind != 0 {
					return Value{}, raise("TypeError", "Struct() got an unexpected keyword argument '%s'", k)
				}
				f = kwv[i]
			}
			if f.Kind == 0 {
				return Value{}, raise("TypeError", "Struct() missing required argument 'format' (pos 1)")
			}
			if len(args) > 2 {
				return Value{}, raise("TypeError", "Struct() takes at most 1 argument (%d given)", len(args)-1)
			}
			sf, fs, err := r.structFormatOf(f)
			if err != nil {
				return Value{}, err
			}
			fv, err := r.newStr(fs)
			if err != nil {
				return Value{}, err
			}
			r.setField(st, 1+stFormat, fv)
			r.ioSetInt(st, stSize, sf.size)
			return None, nil
		}))},
		{"iter_unpack", methodFn("iter_unpack", raising(func(r *Runtime, args []Value) (Value, error) {
			sf, fv, err := r.structSelf(args[0], "iter_unpack")
			if err != nil {
				return Value{}, err
			}
			if err := arity("iter_unpack", args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			return r.structIterUnpack(sf, fv, args[1])
		}))},
		{"pack", methodFn("pack", raising(func(r *Runtime, args []Value) (Value, error) {
			sf, _, err := r.structSelf(args[0], "pack")
			if err != nil {
				return Value{}, err
			}
			if len(args)-1 != sf.nvals {
				return Value{}, r.structError("pack expected %d items for packing (got %d)", sf.nvals, len(args)-1)
			}
			b, err := r.structPack(sf, args[1:])
			if err != nil {
				return Value{}, err
			}
			return r.newBytes(string(b))
		}))},
		{"pack_into", methodFn("pack_into", raising(func(r *Runtime, args []Value) (Value, error) {
			sf, _, err := r.structSelf(args[0], "pack_into")
			if err != nil {
				return Value{}, err
			}
			return r.structPackInto(sf, args[1:])
		}))},
		{"unpack", methodFn("unpack", raising(func(r *Runtime, args []Value) (Value, error) {
			sf, _, err := r.structSelf(args[0], "unpack")
			if err != nil {
				return Value{}, err
			}
			if err := arity("unpack", args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			return r.structUnpackExact(sf, args[1])
		}))},
		{"unpack_from", methodKw("unpack_from", raisingKw(func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			sf, _, err := r.structSelf(args[0], "unpack_from")
			if err != nil {
				return Value{}, err
			}
			buffer, offset, err := unpackFromArgs(args[1:], kwn, kwv)
			if err != nil {
				return Value{}, err
			}
			return r.structUnpackFrom(sf, buffer, offset)
		}))},
		{"__sizeof__", methodFn("__sizeof__", raising(func(r *Runtime, args []Value) (Value, error) {
			sf, _, err := r.structSelf(args[0], "__sizeof__")
			if err != nil {
				return Value{}, err
			}
			// sizeof(PyStructObject) and a formatcode per code and the terminator, as s_sizeof.
			return Int(int64(72 + 24*(len(sf.codes)+1))), nil
		}))},
	}
	structAttrs = []nativeAttr{
		{"format", false, methodFn("format", func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ioState(args[0], ioStruct, "format")
			if err != nil {
				return Value{}, err
			}
			if fv := r.ioField(st, stFormat); fv.Kind != model.KNone {
				return fv, nil
			}
			return r.newStr("")
		}), -1},
		{"size", false, methodFn("size", func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ioState(args[0], ioStruct, "size")
			if err != nil {
				return Value{}, err
			}
			return Int(int64(r.ioInt(st, stSize))), nil
		}), -1},
	}
	iterState := func(r *Runtime, self Value) (mem.Ref, *structFormat, []byte, error) {
		st, err := r.ioState(self, ioStructIter, "__next__")
		if err != nil {
			return 0, nil, nil, err
		}
		sf, _, err := r.structFormatOf(r.ioField(st, siStruct))
		if err != nil {
			return 0, nil, nil, err
		}
		b, err := r.ioBuffer(r.ioField(st, siBuffer), "")
		return st, sf, b, err
	}
	structIterMembers = []member{
		{"__iter__", methodFn("__iter__", func(r *Runtime, args []Value) (Value, error) { return args[0], nil })},
		{"__next__", methodFn("__next__", func(r *Runtime, args []Value) (Value, error) {
			st, sf, b, err := iterState(r, args[0])
			if err != nil {
				return Value{}, r.structRaise(err)
			}
			pos := r.ioInt(st, siPos)
			if pos+sf.size > len(b) {
				return Value{}, raise("StopIteration", "")
			}
			r.ioSetInt(st, siPos, pos+sf.size)
			return r.structUnpack(sf, b[pos:pos+sf.size])
		})},
		{"__length_hint__", methodFn("__length_hint__", func(r *Runtime, args []Value) (Value, error) {
			st, sf, b, err := iterState(r, args[0])
			if err != nil {
				return Value{}, err
			}
			return Int(int64((len(b) - r.ioInt(st, siPos)) / sf.size)), nil
		})},
	}
	spec("_struct").consts = func(r *Runtime) ([]moduleConst, error) {
		bases, err := r.newTuple([]Value{typeValue(typeIDs["Exception"])})
		if err != nil {
			return nil, err
		}
		errCls, err := r.goClassBases("struct", "error", bases, nil)
		if err != nil {
			return nil, err
		}
		r.hold(errCls)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(errCls)
		r.hostClasses["_struct.error"] = errCls
		cls, err := r.goClass("_struct", "Struct", typeValue(tyObject), structMembers)
		if err != nil {
			return nil, err
		}
		r.hold(cls)
		if err := r.addNativeAttrs(cls, structAttrs); err != nil {
			return nil, err
		}
		r.forever(cls)
		r.hostClasses["_struct.Struct"] = cls
		it, err := r.goClass("_struct", "unpack_iterator", typeValue(tyObject), structIterMembers)
		if err != nil {
			return nil, err
		}
		r.forever(it)
		r.hostClasses["_struct.unpack_iterator"] = it
		r.markFinal(it, "_struct.unpack_iterator")
		r.markNoNew(it)
		return []moduleConst{{"error", errCls}, {"Struct", cls}}, nil
	}
}

// unpackFromArgs is unpack_from's buffer and offset=0, by position or by name.
func unpackFromArgs(args []Value, kwn []string, kwv []Value) (Value, Value, error) {
	var buffer, offset Value
	if len(args) > 2 {
		return Value{}, Value{}, raise("TypeError", "unpack_from() takes at most 3 arguments (%d given)", len(args)+1)
	}
	if len(args) > 0 {
		buffer = args[0]
	}
	if len(args) > 1 {
		offset = args[1]
	}
	for i, k := range kwn {
		switch {
		case k == "buffer" && buffer.Kind == 0:
			buffer = kwv[i]
		case k == "offset" && offset.Kind == 0:
			offset = kwv[i]
		default:
			return Value{}, Value{}, raise("TypeError", "unpack_from() got an unexpected keyword argument '%s'", k)
		}
	}
	if buffer.Kind == 0 {
		return Value{}, Value{}, raise("TypeError", "unpack_from() missing required argument 'buffer' (pos 2)")
	}
	return buffer, offset, nil
}

// float16Bits is PyFloat_Pack2: x as a half float, rounding half to even; false when it overflows.
func float16Bits(x float64) (uint16, bool) {
	var sign, e, bits uint16
	switch {
	case x == 0:
		if math.Signbit(x) {
			sign = 1
		}
	case math.IsInf(x, 0):
		if x < 0 {
			sign = 1
		}
		e = 0x1f
	case math.IsNaN(x):
		if math.Signbit(x) {
			sign = 1
		}
		e, bits = 0x1f, 512
	default:
		if x < 0 {
			sign, x = 1, -x
		}
		f, exp := math.Frexp(x)
		f, exp = f*2, exp-1
		switch {
		case exp >= 16:
			return 0, false
		case exp < -25:
			f, exp = 0, 0
		case exp < -14:
			f, exp = math.Ldexp(f, 14+exp), 0
		default:
			exp += 15
			f--
		}
		f *= 1024
		b := uint16(f)
		if rem := f - float64(b); rem > 0.5 || rem == 0.5 && b%2 == 1 {
			b++
			if b == 1024 {
				b = 0
				exp++
				if exp == 31 {
					return 0, false
				}
			}
		}
		e, bits = uint16(exp), b
	}
	return bits | e<<10 | sign<<15, true
}

func float16Value(h uint16) float64 {
	sign := 1.0
	if h&0x8000 != 0 {
		sign = -1
	}
	exp := int(h >> 10 & 0x1f)
	mant := float64(h & 0x3ff)
	switch exp {
	case 0:
		return sign * mant * math.Pow(2, -24)
	case 31:
		if mant == 0 {
			return sign * math.Inf(1)
		}
		return math.NaN()
	}
	return sign * (1 + mant/1024) * math.Pow(2, float64(exp-15))
}

func init() { lazyInits = append(lazyInits, lazyInit94) }
