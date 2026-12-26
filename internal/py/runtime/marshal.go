package runtime

import (
	"encoding/binary"
	"math"
	"math/big"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unitcache"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/warpfile"
)

// marshal is CPython's Python/marshal.c format, version 4 (docs/56 §7.55), for the values a program
// has: None, the booleans, StopIteration and Ellipsis, ints, floats, complex numbers, str, bytes,
// tuples, lists, dicts, sets and frozensets. A code object is warp's, not CPython bytecode: 'c' holds
// its unit's .warp artifact (whose fingerprint confines it to the build that wrote it, as a .pyc's
// magic number confines it to one CPython), the function's index in it and the unit's live constants.
// 'C', read and never written, is a .pyc stub's: the key of the unit in the unit store, the
// function's index, the language, the file name the unit reports and the package it was compiled
// for; a unit not in the store is compiled again from that file while it is the unit's source.
// CPython flags for reference every value whose reference count is above one, which warp has not:
// an immutable value (int, float, complex, str, bytes, tuple, frozenset) is flagged, as CPython's
// nearly always are (cached small ints, constants, interned strings), and a list, dict, set or
// bytearray is flagged when it appears more than once in what is dumped, where a fresh one in
// CPython has a count of one. The bytes can differ only where that guess does.

const marshalVersion = 4

type marshalW struct {
	r       *Runtime
	out     []byte
	version int
	refs    map[Value]int
	shared  map[Value]bool
	depth   int
}

// countShared finds the mutable containers that appear more than once in v.
func (w *marshalW) countShared(v Value, seen map[Value]int, depth int) error {
	if depth > 2000 {
		return raise("ValueError", "object too deeply nested to marshal")
	}
	switch v.Kind {
	case model.KList, model.KDict, model.KSet, model.KByteArray:
		if seen[v]++; seen[v] > 1 {
			w.shared[v] = true
			return nil
		}
	case model.KTuple, model.KFrozenSet:
	default:
		return nil
	}
	var items []Value
	switch v.Kind {
	case model.KDict:
		keys, vals := w.r.dictRecords(mem.Ref(v.Payload))
		items = append(keys, vals...)
	case model.KTuple:
		items = w.r.tupleItems(v)
	case model.KByteArray:
	default:
		var err error
		if items, err = w.r.items(v); err != nil {
			return err
		}
	}
	for _, x := range items {
		if err := w.countShared(x, seen, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// flagged writes code with the reference flag when v is to be referenced again, or the reference
// when it was written already; done is true for a reference.
func (w *marshalW) flagged(v Value, code byte) (byte, bool) {
	if w.version < 3 {
		return code, false
	}
	switch v.Kind {
	case model.KList, model.KDict, model.KSet, model.KByteArray:
		if !w.shared[v] {
			return code, false
		}
	}
	if i, ok := w.refs[v]; ok {
		w.byte('r')
		w.int32(int32(i))
		return 0, true
	}
	w.refs[v] = len(w.refs)
	return code | 0x80, false
}

func (w *marshalW) byte(b byte)   { w.out = append(w.out, b) }
func (w *marshalW) int32(n int32) { w.out = binary.LittleEndian.AppendUint32(w.out, uint32(n)) }
func (w *marshalW) float(f float64) {
	w.out = binary.LittleEndian.AppendUint64(w.out, math.Float64bits(f))
}
func (w *marshalW) sized(code byte, flag byte, s string) {
	w.byte(code | flag)
	w.int32(int32(len(s)))
	w.out = append(w.out, s...)
}

func (w *marshalW) value(v Value) error {
	if w.depth++; w.depth > 2000 {
		return raise("ValueError", "object too deeply nested to marshal")
	}
	defer func() { w.depth-- }()
	switch v.Kind {
	case model.KNone:
		w.byte('N')
		return nil
	case model.KBool:
		if v.Payload != 0 {
			w.byte('T')
		} else {
			w.byte('F')
		}
		return nil
	case model.KEllipsis:
		w.byte('.')
		return nil
	case model.KType:
		if int(v.Payload) == typeIDs["StopIteration"] {
			w.byte('S')
			return nil
		}
	case model.KInt:
		if n := int64(v.Payload); n >= math.MinInt32 && n <= math.MaxInt32 {
			if c, done := w.flagged(v, 'i'); !done {
				w.byte(c)
				w.int32(int32(n))
			}
			return nil
		}
		w.long(v, big.NewInt(int64(v.Payload)))
		return nil
	case value.KindBigInt:
		w.long(v, w.r.bigOf(v))
		return nil
	case model.KFloat:
		if c, done := w.flagged(v, 'g'); !done {
			w.byte(c)
			w.float(math.Float64frombits(v.Payload))
		}
		return nil
	case model.KComplex:
		if c, done := w.flagged(v, 'y'); !done {
			cv := w.r.cplxOf(v)
			w.byte(c)
			w.float(cv.re)
			w.float(cv.im)
		}
		return nil
	}
	c, done := w.flagged(v, 0)
	if done {
		return nil
	}
	flag := c & 0x80
	switch v.Kind {
	case value.KindString:
		s := w.r.m.ReadString(mem.Ref(v.Payload))
		ascii := true
		for i := 0; i < len(s); i++ {
			if s[i] >= 0x80 {
				ascii = false
				break
			}
		}
		// CPython interns the strings that read as names, and writes them as interned.
		interned := s != ""
		for i := 0; i < len(s); i++ {
			if c := s[i]; !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				interned = false
				break
			}
		}
		switch {
		case ascii && w.version >= 4 && len(s) < 256:
			w.byte(map[bool]byte{false: 'z', true: 'Z'}[interned] | flag)
			w.byte(byte(len(s)))
			w.out = append(w.out, s...)
		case ascii && w.version >= 4:
			w.sized(map[bool]byte{false: 'a', true: 'A'}[interned], flag, s)
		default:
			enc, err := w.r.encodeStr(utf8Encoder, s, "surrogatepass")
			if err != nil {
				return w.r.uniErr(err)
			}
			w.sized('u', flag, enc)
		}
	case model.KBytes, model.KByteArray:
		w.sized('s', flag, w.r.bytesOf(v))
	case model.KMemView:
		b, err := w.r.bytesArg(v)
		if err != nil {
			return err
		}
		w.sized('s', flag, b)
	case model.KObj:
		if fi, ok := w.r.codeFunc(v); ok {
			return w.code(fi, flag)
		}
		if !w.r.isBuffer(v) {
			return raise("ValueError", "unmarshallable object")
		}
		b, err := w.r.bytesArg(v)
		if err != nil {
			return err
		}
		w.sized('s', flag, b)
	case model.KTuple:
		items := w.r.tupleItems(v)
		if w.version >= 4 && len(items) < 256 {
			w.byte(')' | flag)
			w.byte(byte(len(items)))
		} else {
			w.byte('(' | flag)
			w.int32(int32(len(items)))
		}
		for _, x := range items {
			if err := w.value(x); err != nil {
				return err
			}
		}
	case model.KList, model.KSet, model.KFrozenSet:
		items, err := w.r.items(v)
		if err != nil {
			return err
		}
		w.byte(map[uint64]byte{model.KList: '[', model.KSet: '<', model.KFrozenSet: '>'}[v.Kind] | flag)
		w.int32(int32(len(items)))
		for _, x := range items {
			if err := w.value(x); err != nil {
				return err
			}
		}
	case model.KDict:
		w.byte('{' | flag)
		keys, vals := w.r.dictRecords(mem.Ref(v.Payload))
		for i := range keys {
			if err := w.value(keys[i]); err != nil {
				return err
			}
			if err := w.value(vals[i]); err != nil {
				return err
			}
		}
		w.byte('0')
	default:
		return raise("ValueError", "unmarshallable object")
	}
	return nil
}

// code writes function fi's code object.
func (w *marshalW) code(fi int, flag byte) error {
	u := w.r.unitOf(fi)
	blob, err := warpfile.EncodeCode(u.art)
	if err != nil {
		return raise("ValueError", "unmarshallable object (%v)", err)
	}
	w.sized('c', flag, string(blob))
	w.int32(int32(fi - u.base))
	w.int32(int32(len(u.live)))
	for _, x := range u.live {
		if err := w.value(x); err != nil {
			return err
		}
	}
	return nil
}

// long writes an int too large for 'i' as its sign and magnitude in 15-bit digits.
func (w *marshalW) long(v Value, n *big.Int) {
	c, done := w.flagged(v, 'l')
	if done {
		return
	}
	w.byte(c)
	mag := new(big.Int).Abs(n)
	var digits []uint16
	for mag.Sign() > 0 {
		digits = append(digits, uint16(new(big.Int).And(mag, big.NewInt(0x7fff)).Int64()))
		mag.Rsh(mag, 15)
	}
	size := int32(len(digits))
	if n.Sign() < 0 {
		size = -size
	}
	w.int32(size)
	for _, d := range digits {
		w.out = binary.LittleEndian.AppendUint16(w.out, d)
	}
}

type marshalR struct {
	r     *Runtime
	in    string
	pos   int
	refs  []Value
	depth int
}

func eofErr() error { return raise("EOFError", "EOF read where object expected") }

func (m *marshalR) take(n int) (string, error) {
	if n < 0 || m.pos+n > len(m.in) {
		return "", raise("EOFError", "marshal data too short")
	}
	s := m.in[m.pos : m.pos+n]
	m.pos += n
	return s, nil
}

func (m *marshalR) int32() (int32, error) {
	s, err := m.take(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.LittleEndian.Uint32([]byte(s))), nil
}

func (m *marshalR) float() (float64, error) {
	s, err := m.take(8)
	if err != nil {
		return 0, err
	}
	return math.Float64frombits(binary.LittleEndian.Uint64([]byte(s))), nil
}

func (m *marshalR) value() (Value, error) {
	if m.depth++; m.depth > 2000 {
		return Value{}, raise("ValueError", "recursion limit exceeded")
	}
	defer func() { m.depth-- }()
	if m.pos >= len(m.in) {
		return Value{}, eofErr()
	}
	code := m.in[m.pos]
	m.pos++
	flag := code&0x80 != 0
	code &^= 0x80
	slot := -1
	if flag {
		slot = len(m.refs)
		m.refs = append(m.refs, None)
	}
	v, err := m.decode(code)
	if err != nil {
		return Value{}, err
	}
	if slot >= 0 {
		m.refs[slot] = v
	}
	m.r.hold(v)
	return v, nil
}

func (m *marshalR) decode(code byte) (Value, error) {
	r := m.r
	switch code {
	case 'N':
		return None, nil
	case 'F':
		return Bool(false), nil
	case 'T':
		return Bool(true), nil
	case '.':
		return Value{Kind: model.KEllipsis, Payload: 0}, nil
	case 'S':
		return typeValue(typeIDs["StopIteration"]), nil
	case 'i':
		n, err := m.int32()
		return Int(int64(n)), err
	case 'l':
		size, err := m.int32()
		if err != nil {
			return Value{}, err
		}
		n := int(size)
		if n < 0 {
			n = -n
		}
		x := new(big.Int)
		for i := 0; i < n; i++ {
			s, err := m.take(2)
			if err != nil {
				return Value{}, err
			}
			d := binary.LittleEndian.Uint16([]byte(s))
			if d > 0x7fff {
				return Value{}, raise("ValueError", "bad marshal data (digit out of range in long)")
			}
			x.Or(x, new(big.Int).Lsh(big.NewInt(int64(d)), uint(15*i)))
		}
		if size < 0 {
			x.Neg(x)
		}
		return r.newBig(x)
	case 'g':
		f, err := m.float()
		return Float(f), err
	case 'y':
		re, err := m.float()
		if err != nil {
			return Value{}, err
		}
		im, err := m.float()
		if err != nil {
			return Value{}, err
		}
		return r.newComplex(cplx{re, im})
	case 's', 'a', 'A', 'u', 't', 'z', 'Z':
		var n int
		if code == 'z' || code == 'Z' {
			s, err := m.take(1)
			if err != nil {
				return Value{}, err
			}
			n = int(s[0])
		} else {
			size, err := m.int32()
			if err != nil {
				return Value{}, err
			}
			n = int(size)
		}
		s, err := m.take(n)
		if err != nil {
			return Value{}, err
		}
		switch code {
		case 's':
			return r.newBytes(s)
		case 'u', 't':
			if utf8.ValidString(s) {
				return r.newStr(s)
			}
			out, _, err := r.decodeStr(utf8Decoder, s, "surrogatepass", true)
			if err != nil {
				return Value{}, r.uniErr(err)
			}
			return r.newStr(out)
		}
		return r.newStr(s)
	case '(', ')', '[', '<', '>':
		var n int
		if code == ')' {
			s, err := m.take(1)
			if err != nil {
				return Value{}, err
			}
			n = int(s[0])
		} else {
			size, err := m.int32()
			if err != nil {
				return Value{}, err
			}
			if size < 0 {
				return Value{}, raise("ValueError", "bad marshal data (size out of range)")
			}
			n = int(size)
		}
		items := make([]Value, 0, min(n, 1<<16))
		for i := 0; i < n; i++ {
			x, err := m.value()
			if err != nil {
				return Value{}, err
			}
			items = append(items, x)
		}
		switch code {
		case '(', ')':
			return r.newTuple(items)
		case '[':
			return r.newList(items)
		}
		s, err := r.newSet()
		if err != nil {
			return Value{}, err
		}
		for _, x := range items {
			if err := r.setAdd(mem.Ref(s.Payload), x); err != nil {
				return Value{}, err
			}
		}
		if code == '>' {
			s.Kind = model.KFrozenSet
		}
		return s, nil
	case '{':
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		for {
			if m.pos < len(m.in) && m.in[m.pos] == '0' {
				m.pos++
				return d, nil
			}
			k, err := m.value()
			if err != nil {
				return Value{}, err
			}
			v, err := m.value()
			if err != nil {
				return Value{}, err
			}
			if err := r.dictSet(mem.Ref(d.Payload), k, v); err != nil {
				return Value{}, err
			}
		}
	case 'r':
		i, err := m.int32()
		if err != nil {
			return Value{}, err
		}
		if i < 0 || int(i) >= len(m.refs) {
			return Value{}, raise("ValueError", "bad marshal data (invalid reference)")
		}
		return m.refs[i], nil
	case 'c':
		return m.code()
	case 'C':
		return m.stub()
	}
	return Value{}, raise("ValueError", "bad marshal data (unknown type code)")
}

// code reads a code object: it loads the artifact as a unit of its own.
func (m *marshalR) code() (Value, error) {
	size, err := m.int32()
	if err != nil {
		return Value{}, err
	}
	blob, err := m.take(int(size))
	if err != nil {
		return Value{}, err
	}
	fi, err := m.int32()
	if err != nil {
		return Value{}, err
	}
	n, err := m.int32()
	if err != nil {
		return Value{}, err
	}
	if n < 0 {
		return Value{}, raise("ValueError", "bad marshal data (code constants out of range)")
	}
	var live []Value
	for range n {
		x, err := m.value()
		if err != nil {
			return Value{}, err
		}
		live = append(live, x)
	}
	art, err := warpfile.DecodeCode([]byte(blob))
	if err == nil && art.Lang != bytecode.LangPy {
		err = warpfile.ErrMalformed
	}
	if err != nil {
		return Value{}, raise("ValueError", "bad marshal data (%v)", err)
	}
	if fi < 0 || int(fi) >= len(art.Funcs) {
		return Value{}, raise("ValueError", "bad marshal data (code index out of range)")
	}
	for _, k := range art.Constants {
		if k.Kind == model.KLiveConst && k.Payload >= uint64(len(live)) {
			return Value{}, raise("ValueError", "bad marshal data (code constants out of range)")
		}
	}
	u, err := m.r.addUnit(frozenUnit{art, fnCalls(art)}, live)
	if err != nil {
		return Value{}, err
	}
	return m.r.codeObject(u.base + int(fi))
}

// stub reads a .pyc stub's code object: the unit it names in the runtime's unit store.
func (m *marshalR) stub() (Value, error) {
	k, err := m.take(len(unitcache.Key{}))
	if err != nil {
		return Value{}, err
	}
	fi, err := m.int32()
	if err != nil {
		return Value{}, err
	}
	lang, err := m.take(2)
	if err != nil {
		return Value{}, err
	}
	n, err := m.int32()
	if err != nil {
		return Value{}, err
	}
	name, err := m.take(int(n))
	if err != nil {
		return Value{}, err
	}
	if n, err = m.int32(); err != nil {
		return Value{}, err
	}
	pkg, err := m.take(int(n))
	if err != nil {
		return Value{}, err
	}
	if bytecode.Lang(binary.LittleEndian.Uint16([]byte(lang))) != bytecode.LangPy {
		return Value{}, raise("ValueError", "bad marshal data (code unit of another language)")
	}
	key := unitcache.Key([]byte(k))
	var art *bytecode.Artifact
	if st := m.r.opts.UnitStore; st != nil {
		art = unitcache.LoadKey(st, key, bytecode.LangPy, name)
	}
	if art == nil {
		// A unit gone from the store (pruned, another cache or none) is compiled again from the
		// module's source while that source is the one the unit was compiled from, as the import
		// statement does: importlib's SourceLoader passes any current .pyc here.
		return m.r.stubSource(key, name, pkg, int(fi))
	}
	if fi < 0 || int(fi) >= len(art.Funcs) {
		return Value{}, raise("ValueError", "bad marshal data (code index out of range)")
	}
	u, err := m.r.addUnit(frozenUnit{art, fnCalls(art)}, nil)
	if err != nil {
		return Value{}, err
	}
	return m.r.codeObject(u.base + int(fi))
}

// stubSource is code fi of the module file compiled for package pkg when its source still compiles
// to the unit stored under key. The unit goes back into the store; the .pyc is left as it is.
func (r *Runtime) stubSource(key unitcache.Key, file, pkg string, fi int) (Value, error) {
	missing := raise("ValueError", "bad marshal data (code unit not in the compile cache)")
	src, _, ok, err := r.readSource(file)
	if err != nil || !ok {
		return Value{}, missing
	}
	optimize, opts := r.opts.Config.Flags.Optimize, r.parseOptions(file)
	spec := unitSpec(src, file, compiler.ModeExec, pkg, optimize, opts)
	if spec.Key() != key {
		return Value{}, missing
	}
	u, err := r.compileUnit(src, "", file, compiler.ModeExec, pkg, optimize, opts, false)
	if err != nil {
		return Value{}, err
	}
	if st := r.opts.UnitStore; st != nil && !r.dontWriteBytecode() {
		unitcache.Save(st, spec, u.art)
	}
	if fi < 0 || fi >= len(u.art.Funcs) {
		return Value{}, raise("ValueError", "bad marshal data (code index out of range)")
	}
	return r.codeObject(u.base + fi)
}

func lazyInit36() {
	dumps := func(r *Runtime, v Value, version Value) (string, error) {
		ver := marshalVersion
		if version.Kind != 0 {
			var err error
			if ver, err = r.clinicInt(version); err != nil {
				return "", err
			}
		}
		w := &marshalW{r: r, version: int(ver), refs: map[Value]int{}, shared: map[Value]bool{}}
		if err := w.countShared(v, map[Value]int{}, 0); err != nil {
			return "", err
		}
		if err := w.value(v); err != nil {
			return "", err
		}
		return string(w.out), nil
	}
	modKw("marshal", "dumps", []string{"value", "version", "allow_code"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("dumps", args, 1, 2); err != nil {
			return Value{}, err
		}
		s, err := dumps(r, args[0], kwOr(kw, args, 1, "version", Value{}))
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(s)
	})
	modKw("marshal", "loads", []string{"bytes", "allow_code"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("loads", args, 1, 1); err != nil {
			return Value{}, err
		}
		s, err := r.bytesArg(args[0])
		if err != nil {
			return Value{}, err
		}
		return (&marshalR{r: r, in: s}).value()
	})
	modKw("marshal", "dump", []string{"value", "file", "version", "allow_code"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("dump", args, 2, 3); err != nil {
			return Value{}, err
		}
		s, err := dumps(r, args[0], kwOr(kw, args, 2, "version", Value{}))
		if err != nil {
			return Value{}, err
		}
		fn, self, err := r.loadMethod(args[1], "write")
		if err != nil {
			return Value{}, err
		}
		b, err := r.newBytes(s)
		if err != nil {
			return Value{}, err
		}
		call := []Value{b}
		if self.Kind != 0 {
			call = []Value{self, b}
		}
		return r.call(fn, call)
	})
	modKw("marshal", "load", []string{"file", "allow_code"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("load", args, 1, 1); err != nil {
			return Value{}, err
		}
		fn, self, err := r.loadMethod(args[0], "read")
		if err != nil {
			return Value{}, err
		}
		call := []Value{}
		if self.Kind != 0 {
			call = []Value{self}
		}
		data, err := r.call(fn, call)
		if err != nil {
			return Value{}, err
		}
		s, err := r.bytesArg(data)
		if err != nil {
			return Value{}, err
		}
		if s == "" {
			return Value{}, eofErr()
		}
		mr := &marshalR{r: r, in: s}
		v, err := mr.value()
		if err != nil {
			return Value{}, err
		}
		// The file is left just past the value, as CPython's reader, which reads what it needs,
		// leaves it: seek back over what was read beyond it.
		if extra := len(s) - mr.pos; extra > 0 {
			if seek, sself, err := r.loadMethod(args[0], "seek"); err == nil {
				call := []Value{Int(int64(-extra)), Int(1)}
				if sself.Kind != 0 {
					call = append([]Value{sself}, call...)
				}
				if _, err := r.call(seek, call); err != nil {
					return Value{}, err
				}
			}
		}
		return v, nil
	})
	spec("marshal").consts = func(r *Runtime) ([]moduleConst, error) {
		return []moduleConst{{"version", Int(marshalVersion)}}, nil
	}
}

func init() { lazyInits = append(lazyInits, lazyInit36) }
