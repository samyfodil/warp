package runtime

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// memoryview (docs/56 §7.48): a RecMemView record over the bytes of a bytes or bytearray (its
// exporter), with CPython's formats, shape and strides, cast, slicing and release. A bytearray
// counts the views exporting it in its buffer's flags (ABExportShift), and refuses to change size
// while one is live. A view the program dropped without release() is live until a collection finds
// it unreachable, so a resize that finds exports first collects: CPython releases such a view the
// moment its last reference goes.

const (
	mvObj = iota
	mvOff
	mvFmt
	mvItem
	mvRO
	mvReleased
	mvShape
	mvStrides
	mvExports // the views __buffer__ made of this view, which keep it from being released
)

var tyMemoryview int

func (r *Runtime) mvRef(v Value) mem.Ref { return mem.Ref(v.Payload) }

func (r *Runtime) mvInts(t Value) []int {
	xs := r.tupleItems(t)
	out := make([]int, len(xs))
	for i, x := range xs {
		out[i] = int(int64(x.Payload))
	}
	return out
}

func (r *Runtime) mvTuple(xs []int) (Value, error) {
	vals := make([]Value, len(xs))
	for i, x := range xs {
		vals[i] = Int(int64(x))
	}
	return r.newTuple(vals)
}

// newMemView makes a view of exporter obj: a bytes, a bytearray, another view, or an object whose
// __buffer__ returns a view.
func (r *Runtime) newMemView(obj Value) (Value, error) {
	switch obj.Kind {
	case model.KMemView:
		if err := r.mvCheck(obj); err != nil {
			return Value{}, err
		}
		ref := r.mvRef(obj)
		return r.mvMake(r.field(ref, mvObj), int(r.intField(ref, mvOff)), r.field(ref, mvFmt), int(r.intField(ref, mvItem)),
			r.intField(ref, mvRO) != 0, r.mvInts(r.field(ref, mvShape)), r.mvInts(r.field(ref, mvStrides)))
	case model.KBytes, model.KByteArray:
		n := len(r.bytesOf(obj))
		f, err := r.newStr("B")
		if err != nil {
			return Value{}, err
		}
		return r.mvMake(obj, 0, f, 1, obj.Kind == model.KBytes, []int{n}, []int{1})
	}
	fn, ok := r.specialAny(obj, "__buffer__")
	if st, d, err := r.arraySelf(obj, "__buffer__"); err == nil && (!ok || r.isArrayBuffer(fn)) {
		f, err := r.newStr(d.format)
		if err != nil {
			return Value{}, err
		}
		return r.mvMake(obj, 0, f, d.size, false, []int{r.arrayLen(st, d)}, []int{d.size})
	}
	// A subclass of bytes or bytearray exports its value through the builtin's buffer, unless it
	// defines its own __buffer__; the view's obj is the instance.
	if u := r.unwrap(obj); (u.Kind == model.KBytes || u.Kind == model.KByteArray) &&
		(!ok || r.isTypeMethod(fn, tyBytes, "__buffer__") || r.isTypeMethod(fn, tyBytearray, "__buffer__")) {
		f, err := r.newStr("B")
		if err != nil {
			return Value{}, err
		}
		return r.mvMake(obj, 0, f, 1, u.Kind == model.KBytes, []int{len(r.bytesOf(u))}, []int{1})
	}
	if ok {
		v, err := r.callSpecial(fn, obj, Int(0))
		if err != nil {
			return Value{}, err
		}
		if v.Kind != model.KMemView {
			return Value{}, raise("TypeError", "__buffer__ returned non-memoryview object")
		}
		return v, nil
	}
	return Value{}, raise("TypeError", "memoryview: a bytes-like object is required, not '%s'", r.typeName(obj))
}

func (r *Runtime) mvMake(obj Value, off int, fmtv Value, item int, ro bool, shape, strides []int) (Value, error) {
	sh, err := r.mvTuple(shape)
	if err != nil {
		return Value{}, err
	}
	st, err := r.mvTuple(strides)
	if err != nil {
		return Value{}, err
	}
	ref, err := r.newRecord(model.RecMemView, obj, rawInt(int64(off)), fmtv, rawInt(int64(item)), rawInt(int64(b2i(ro))), rawInt(0), sh, st, rawInt(0))
	if err != nil {
		return Value{}, err
	}
	v := r.held(Value{Kind: model.KMemView, Payload: uint64(ref)})
	u := r.mvStore(obj)
	if u.Kind == model.KByteArray {
		r.addExports(u, 1)
	}
	if obj.Kind == model.KMemView {
		r.mvAddExports(obj, 1)
	}
	if u.Kind == model.KByteArray || obj.Kind == model.KMemView {
		if err := r.registerView(v); err != nil {
			return Value{}, err
		}
	}
	return v, nil
}

func (r *Runtime) mvAddExports(v Value, d int) {
	ref := r.mvRef(v)
	r.setIntField(ref, mvExports, max(r.intField(ref, mvExports)+int64(d), 0))
}

// mvUnexport is what a view of exporter obj the program dropped gives back. An exporter left
// unmarked too is settled as well: a finalizer may yet resurrect it (a BytesIO's close).
func (r *Runtime) mvUnexport(obj Value) {
	if u := r.mvStore(obj); u.Kind == model.KByteArray {
		r.addExports(u, -1)
	}
	if obj.Kind == model.KMemView {
		r.mvAddExports(obj, -1)
	}
}

// Buffer request flags (PyBUF_*) that __buffer__ honours.
const (
	pyBufWritable  = 0x1
	pyBufFormat    = 0x4
	pyBufND        = 0x8
	pyBufStrides   = 0x18
	pyBufCContig   = 0x38
	pyBufFContig   = 0x58
	pyBufAnyContig = 0x98
)

// bufferWrapperArgs is the arity check of the __buffer__ and __release_buffer__ slot wrappers
// (args holds self).
func bufferWrapperArgs(args []Value) error {
	if len(args) != 2 {
		return raise("TypeError", " expected 1 argument, got %d", len(args)-1)
	}
	return nil
}

// bufferFlags is wrap_buffer's flags argument: PyNumber_AsSsize_t, then an int.
func (r *Runtime) bufferFlags(v Value) (int, error) {
	n, err := r.repeatCount(v)
	if err != nil {
		return 0, err
	}
	if n > math.MaxInt32 {
		return 0, raise("OverflowError", "buffer flags too large")
	}
	return n, nil
}

// exporterView is obj.__buffer__(flags) for a builtin exporter: the view its getbuffer slot fills
// for the request, with obj as the view's obj.
func (r *Runtime) exporterView(obj Value, flags int) (Value, error) {
	bfmt, err := r.newStr("B")
	if err != nil {
		return Value{}, err
	}
	if st, d, err := r.arraySelf(obj, "__buffer__"); err == nil {
		f := bfmt
		if flags&pyBufFormat != 0 {
			if f, err = r.newStr(d.format); err != nil {
				return Value{}, err
			}
		}
		return r.mvMake(obj, 0, f, d.size, false, []int{r.arrayLen(st, d)}, []int{d.size})
	}
	if obj.Kind != model.KMemView {
		u := r.unwrap(obj)
		if flags&pyBufWritable != 0 && u.Kind == model.KBytes {
			return Value{}, raise("BufferError", "Object is not writable.")
		}
		return r.mvMake(obj, 0, bfmt, 1, u.Kind == model.KBytes, []int{len(r.bytesOf(u))}, []int{1})
	}
	if err := r.mvCheck(obj); err != nil {
		return Value{}, err
	}
	ref := r.mvRef(obj)
	ro := r.intField(ref, mvRO) != 0
	item := int(r.intField(ref, mvItem))
	shape, strides := r.mvInts(r.field(ref, mvShape)), r.mvInts(r.field(ref, mvStrides))
	c, ok, err := r.mvAttr(obj, "c_contiguous")
	if err != nil || !ok {
		return Value{}, err
	}
	fc, _, err := r.mvAttr(obj, "f_contiguous")
	if err != nil {
		return Value{}, err
	}
	cContig, fContig := truthyBool(c), truthyBool(fc)
	switch {
	case flags&pyBufWritable != 0 && ro:
		return Value{}, raise("BufferError", "memoryview: underlying buffer is not writable")
	case flags&pyBufCContig == pyBufCContig && !cContig:
		return Value{}, raise("BufferError", "memoryview: underlying buffer is not C-contiguous")
	case flags&pyBufFContig == pyBufFContig && !fContig:
		return Value{}, raise("BufferError", "memoryview: underlying buffer is not Fortran contiguous")
	case flags&pyBufAnyContig == pyBufAnyContig && !cContig && !fContig:
		return Value{}, raise("BufferError", "memoryview: underlying buffer is not contiguous")
	case flags&pyBufStrides != pyBufStrides && !cContig:
		return Value{}, raise("BufferError", "memoryview: underlying buffer is not C-contiguous")
	}
	f := bfmt
	if flags&pyBufFormat != 0 {
		f = r.field(ref, mvFmt)
	}
	if flags&pyBufND == 0 {
		if flags&pyBufFormat != 0 {
			return Value{}, raise("BufferError", "memoryview: cannot cast to unsigned bytes if the format flag is present")
		}
		n := item
		for _, s := range shape {
			n *= s
		}
		shape, strides = []int{n / item}, []int{item}
	}
	return r.mvMake(obj, int(r.intField(ref, mvOff)), f, item, ro, shape, strides)
}

// releaseBuffer is exporter self's __release_buffer__(view) (args holds self): it releases a view
// self exported.
func (r *Runtime) releaseBuffer(args []Value) (Value, error) {
	if err := bufferWrapperArgs(args); err != nil {
		return Value{}, err
	}
	v := args[1]
	if v.Kind != model.KMemView {
		return Value{}, raise("TypeError", "expected a memoryview object")
	}
	ref := r.mvRef(v)
	if r.intField(ref, mvReleased) != 0 {
		return None, nil
	}
	if r.field(ref, mvObj) != args[0] {
		return Value{}, raise("ValueError", "memoryview's buffer is not this object")
	}
	return r.callMethod(v, "release")
}

// mvReleaseChecked is release(): refused while a view __buffer__ made of v is still live.
func (r *Runtime) mvReleaseChecked(v Value) error {
	ref := r.mvRef(v)
	if r.intField(ref, mvReleased) == 0 && r.intField(ref, mvExports) > 0 {
		r.collect(false)
		if n := r.intField(ref, mvExports); n > 0 {
			return raise("BufferError", "memoryview has %d exported buffer%s", n, plural(int(n)))
		}
	}
	r.mvRelease(v)
	return nil
}

// mvStore is the bytes or bytearray holding the buffer of a view's exporter obj: an array's items,
// or the value of a bytes or bytearray (subclass instance).
func (r *Runtime) mvStore(obj Value) Value {
	if obj.Kind == model.KMemView {
		return r.mvStore(r.field(r.mvRef(obj), mvObj))
	}
	if st, k, ok := r.ioKind(obj); ok && k == ioArray {
		return r.arrayStore(st)
	}
	return r.unwrap(obj)
}

// isBuffer is PyObject_CheckBuffer for an instance: its class exports a buffer (__buffer__).
func (r *Runtime) isBuffer(v Value) bool {
	if v.Kind != model.KObj {
		return false
	}
	_, ok := r.special(v, "__buffer__")
	return ok
}

// bufferOf is what a consumer of the buffer protocol reads for v: an array's items (their
// bytearray), the view the __buffer__ of v's class returns, the bytes or bytearray a subclass's
// instance carries, or v itself.
func (r *Runtime) bufferOf(v Value) (Value, error) {
	if v.Kind != model.KObj {
		return v, nil
	}
	fn, ok := r.special(v, "__buffer__")
	if !ok {
		return v, nil
	}
	if r.isTypeMethod(fn, tyBytes, "__buffer__") || r.isTypeMethod(fn, tyBytearray, "__buffer__") {
		return r.unwrap(v), nil
	}
	if st, k, ok := r.ioKind(v); ok && k == ioArray && r.isArrayBuffer(fn) {
		return r.arrayStore(st), nil
	}
	return r.newMemView(v)
}

func (r *Runtime) exports(ba Value) int {
	return int(r.m.ReadU32(r.baData(mem.Ref(ba.Payload)), value.ABFlagsOff) >> value.ABExportShift)
}

func (r *Runtime) addExports(ba Value, d int) {
	ab := r.baData(mem.Ref(ba.Payload))
	f := r.m.ReadU32(ab, value.ABFlagsOff)
	n := max(int(f>>value.ABExportShift)+d, 0)
	r.m.WriteU32(ab, value.ABFlagsOff, f&(1<<value.ABExportShift-1)|uint32(n)<<value.ABExportShift)
}

// registerView puts a bytearray's view on the list the collector settles (viewPass), which holds
// it weakly.
func (r *Runtime) registerView(v Value) error {
	n := 0
	if r.viewList != 0 {
		n = r.tupleLen(r.viewList)
		for i := range n {
			if r.elemAt(r.viewList, i).IsMissing() {
				r.setElemWeak(r.viewList, i, v)
				return nil
			}
		}
	}
	size := uint32(max(4, 2*n))
	e, err := r.heap.NewStorage(size, size, value.ElemFmtHoley)
	if err != nil {
		return err
	}
	for i := range int(size) {
		x := value.Hole
		if i < n {
			x = r.elemAt(r.viewList, i)
		}
		r.setElemWeak(mem.Ref(e), i, x)
	}
	r.setElemWeak(mem.Ref(e), n, v)
	r.viewList = mem.Ref(e)
	return nil
}

// viewPass runs between marking and the sweep: a view left unmarked stops exporting its bytearray.
func (r *Runtime) viewPass() {
	if r.viewList == 0 {
		return
	}
	r.m.Mark(r.viewList)
	for i := range r.tupleLen(r.viewList) {
		v := r.elemAt(r.viewList, i)
		if v.IsMissing() || r.m.IsMarked(mem.Ref(v.Payload)) {
			continue
		}
		r.setElemWeak(r.viewList, i, value.Hole)
		if ref := r.mvRef(v); r.intField(ref, mvReleased) == 0 {
			r.mvUnexport(r.field(ref, mvObj))
		}
	}
}

// resizeCheck is what a bytearray change of size checks: no view still exports it.
func (r *Runtime) resizeCheck(ba Value) error {
	if r.exports(ba) == 0 {
		return nil
	}
	r.collect(false)
	if r.exports(ba) > 0 {
		return raise("BufferError", "Existing exports of data: object cannot be re-sized")
	}
	return nil
}

func (r *Runtime) mvCheck(v Value) error {
	if r.intField(r.mvRef(v), mvReleased) != 0 {
		return raise("ValueError", "operation forbidden on released memoryview object")
	}
	return nil
}

func (r *Runtime) mvRelease(v Value) {
	ref := r.mvRef(v)
	if r.intField(ref, mvReleased) != 0 {
		return
	}
	r.setIntField(ref, mvReleased, 1)
	obj := r.field(ref, mvObj)
	if u := r.mvStore(obj); u.Kind == model.KByteArray {
		r.addExports(u, -1)
	}
	if obj.Kind == model.KMemView {
		r.mvAddExports(obj, -1)
	}
}

// mvBytes is the exporter's bytes now: a copy for bytes, the live buffer for a bytearray.
func (r *Runtime) mvBytes(v Value) []byte {
	obj := r.mvStore(r.field(r.mvRef(v), mvObj))
	if obj.Kind == model.KByteArray {
		ab := r.baData(mem.Ref(obj.Payload))
		n := int(r.m.ReadU32(ab, value.ABByteLenOff))
		return r.m.Body(ab)[value.ABDataOff : value.ABDataOff+n]
	}
	return []byte(r.m.ViewString(mem.Ref(obj.Payload)))
}

func (r *Runtime) mvFormat(v Value) string {
	return r.m.ReadString(mem.Ref(r.field(r.mvRef(v), mvFmt).Payload))
}

// mvItemAt decodes the item at byte offset off.
func (r *Runtime) mvItemAt(v Value, buf []byte, off int) (Value, error) {
	item := int(r.intField(r.mvRef(v), mvItem))
	if off < 0 || off+item > len(buf) {
		return Value{}, raise("IndexError", "index out of bounds on dimension 1")
	}
	sf, err := r.structParsed(r.mvFormat(v))
	if err != nil {
		return Value{}, raise("NotImplementedError", "memoryview: unsupported format %s", r.mvFormat(v))
	}
	vals, err := r.structUnpack(sf, buf[off:off+item])
	if err != nil {
		return Value{}, err
	}
	return r.tupleAt(mem.Ref(vals.Payload), 0), nil
}

// mvOffsets lists the byte offset of every item, in C order.
func (r *Runtime) mvOffsets(v Value) []int {
	ref := r.mvRef(v)
	shape, strides := r.mvInts(r.field(ref, mvShape)), r.mvInts(r.field(ref, mvStrides))
	out := []int{int(r.intField(ref, mvOff))}
	for d := range shape {
		next := make([]int, 0, len(out)*shape[d])
		for _, o := range out {
			for i := range shape[d] {
				next = append(next, o+i*strides[d])
			}
		}
		out = next
	}
	return out
}

func (r *Runtime) mvToBytes(v Value) ([]byte, error) {
	if err := r.mvCheck(v); err != nil {
		return nil, err
	}
	buf := r.mvBytes(v)
	item := int(r.intField(r.mvRef(v), mvItem))
	var out []byte
	for _, o := range r.mvOffsets(v) {
		if o < 0 || o+item > len(buf) {
			return nil, raise("IndexError", "index out of bounds on dimension 1")
		}
		out = append(out, buf[o:o+item]...)
	}
	return out, nil
}

func (r *Runtime) mvToList(v Value) (Value, error) {
	if err := r.mvCheck(v); err != nil {
		return Value{}, err
	}
	ref := r.mvRef(v)
	shape, strides := r.mvInts(r.field(ref, mvShape)), r.mvInts(r.field(ref, mvStrides))
	buf := r.mvBytes(v)
	var build func(d, off int) (Value, error)
	build = func(d, off int) (Value, error) {
		if d == len(shape) {
			return r.mvItemAt(v, buf, off)
		}
		xs := make([]Value, shape[d])
		for i := range xs {
			x, err := build(d+1, off+i*strides[d])
			if err != nil {
				return Value{}, err
			}
			xs[i] = x
		}
		r.hold(xs...)
		return r.newList(xs)
	}
	return build(0, int(r.intField(ref, mvOff)))
}

// mvIndex is the byte offset of item key along the first dimension.
func (r *Runtime) mvIndex(v, key Value, dim int) (int, error) {
	ref := r.mvRef(v)
	shape, strides := r.mvInts(r.field(ref, mvShape)), r.mvInts(r.field(ref, mvStrides))
	k, err := r.toIndex(key)
	if err != nil {
		return 0, raise("TypeError", "memoryview: invalid slice key")
	}
	if k.Kind != model.KInt {
		return 0, raise("IndexError", "cannot fit 'int' into an index-sized integer")
	}
	i := int(int64(k.Payload))
	if i < 0 {
		i += shape[dim]
	}
	if i < 0 || i >= shape[dim] {
		return 0, raise("IndexError", "index out of bounds on dimension %d", dim+1)
	}
	return i * strides[dim], nil
}

func (r *Runtime) mvGetItem(v, key Value) (Value, error) {
	if err := r.mvCheck(v); err != nil {
		return Value{}, err
	}
	ref := r.mvRef(v)
	shape := r.mvInts(r.field(ref, mvShape))
	off := int(r.intField(ref, mvOff))
	switch {
	case key.Kind == model.KEllipsis:
		return v, nil
	case key.Kind == model.KSlice:
		if len(shape) != 1 {
			return Value{}, raise("NotImplementedError", "multi-dimensional slicing is not implemented")
		}
		lo, hi, st := r.sliceParts(key)
		start, _, step, n, err := r.sliceIndices(lo, hi, st, shape[0])
		if err != nil {
			return Value{}, err
		}
		stride := r.mvInts(r.field(ref, mvStrides))[0]
		return r.mvMake(r.field(ref, mvObj), off+int(start)*stride, r.field(ref, mvFmt), int(r.intField(ref, mvItem)),
			r.intField(ref, mvRO) != 0, []int{n}, []int{stride * int(step)})
	case key.Kind == model.KTuple:
		idx := r.tupleItems(key)
		if len(idx) != len(shape) {
			if len(idx) < len(shape) {
				return Value{}, raise("NotImplementedError", "sub-views are not implemented")
			}
			return Value{}, raise("TypeError", "cannot index %d-dimension view with %d-element tuple", len(shape), len(idx))
		}
		for d, k := range idx {
			o, err := r.mvIndex(v, k, d)
			if err != nil {
				return Value{}, err
			}
			off += o
		}
		return r.mvItemAt(v, r.mvBytes(v), off)
	}
	switch len(shape) {
	case 0:
		return Value{}, raise("TypeError", "invalid indexing of 0-dim memory")
	case 1:
	default:
		return Value{}, raise("NotImplementedError", "multi-dimensional sub-views are not implemented")
	}
	o, err := r.mvIndex(v, key, 0)
	if err != nil {
		return Value{}, err
	}
	return r.mvItemAt(v, r.mvBytes(v), off+o)
}

func (r *Runtime) mvSetItem(v, key, x Value) error {
	if err := r.mvCheck(v); err != nil {
		return err
	}
	ref := r.mvRef(v)
	if r.intField(ref, mvRO) != 0 {
		return raise("TypeError", "cannot modify read-only memory")
	}
	shape := r.mvInts(r.field(ref, mvShape))
	item := int(r.intField(ref, mvItem))
	if key.Kind == model.KSlice {
		dst, err := r.mvGetItem(v, key)
		if err != nil {
			return err
		}
		src, err := r.newMemView(x)
		if err != nil {
			return err
		}
		if r.mvFormat(src) != r.mvFormat(dst) || len(r.mvOffsets(src)) != len(r.mvOffsets(dst)) {
			return raise("ValueError", "memoryview assignment: lvalue and rvalue have different structures")
		}
		data, err := r.mvToBytes(src)
		if err != nil {
			return err
		}
		buf := r.mvBytes(dst)
		for i, o := range r.mvOffsets(dst) {
			copy(buf[o:o+item], data[i*item:(i+1)*item])
		}
		return nil
	}
	if len(shape) != 1 {
		return raise("NotImplementedError", "memoryview assignments are currently restricted to ndim = 1")
	}
	o, err := r.mvIndex(v, key, 0)
	if err != nil {
		return err
	}
	sf, err := r.structParsed(r.mvFormat(v))
	if err != nil {
		return raise("NotImplementedError", "memoryview: unsupported format %s", r.mvFormat(v))
	}
	b, err := r.structPack(sf, []Value{x})
	if err != nil {
		// pack_single: an out-of-range value is a ValueError, a wrong type a TypeError.
		if se, ok := err.(*structErr); ok {
			if se.isRange {
				return raise("ValueError", "memoryview: invalid value for format '%s'", r.mvFormat(v))
			}
			return raise("TypeError", "memoryview: invalid type for format '%s'", r.mvFormat(v))
		}
		return err
	}
	off := int(r.intField(ref, mvOff)) + o
	copy(r.mvBytes(v)[off:off+item], b)
	return nil
}

// mvCast is cast(format[, shape]): byte formats to any native one and back, 1-D to N-D and back.
func (r *Runtime) mvCast(v Value, args []Value) (Value, error) {
	if err := r.mvCheck(v); err != nil {
		return Value{}, err
	}
	f, ok := r.strValue(args[0])
	if !ok {
		return Value{}, raise("TypeError", "memoryview: format argument must be a string")
	}
	code := strings.TrimPrefix(f, "@")
	size, ok := 0, false
	if code != "" {
		size, ok = structSize(code[0], true)
	}
	if len(code) != 1 || !ok || strings.ContainsRune("xsp", rune(code[0])) {
		return Value{}, raise("ValueError", "memoryview: destination format must be a native single character format prefixed with an optional '@'")
	}
	ref := r.mvRef(v)
	src := r.mvFormat(v)
	isByte := func(s string) bool { return s == "B" || s == "b" || s == "c" }
	if !isByte(src) && !isByte(code) {
		return Value{}, raise("TypeError", "memoryview: cannot cast between two non-byte formats")
	}
	shape := r.mvInts(r.field(ref, mvShape))
	strides := r.mvInts(r.field(ref, mvStrides))
	item := int(r.intField(ref, mvItem))
	contiguous := true
	for d := len(shape) - 1; d >= 0 && contiguous; d-- {
		want := item
		for _, s := range shape[d+1:] {
			want *= s
		}
		contiguous = shape[d] <= 1 || strides[d] == want
	}
	if !contiguous {
		return Value{}, raise("TypeError", "memoryview: casts are restricted to C-contiguous views")
	}
	nbytes := item
	for _, s := range shape {
		nbytes *= s
	}
	var newShape []int
	if len(args) > 1 {
		xs, err := r.items(args[1])
		if err != nil {
			return Value{}, err
		}
		if len(shape) != 1 && len(xs) != 1 {
			return Value{}, raise("TypeError", "memoryview: cast must be 1D -> ND or ND -> 1D")
		}
		prod, shapeProd := size, int64(1)
		for _, x := range xs {
			// copy_shape: an int, its subclasses' included, as a Py_ssize_t.
			x = r.unwrap(x)
			if !isIntLike(x) {
				return Value{}, raise("ValueError", "memoryview.cast(): elements of shape must be integers > 0")
			}
			n, ok := r.int64Of(x)
			if !ok {
				return Value{}, raise("OverflowError", "Python int too large to convert to C ssize_t")
			}
			if n <= 0 {
				return Value{}, raise("ValueError", "memoryview.cast(): elements of shape must be integers > 0")
			}
			if n > math.MaxInt64/shapeProd {
				return Value{}, raise("ValueError", "memoryview.cast(): product(shape) > SSIZE_MAX")
			}
			shapeProd *= n
			newShape = append(newShape, int(n))
		}
		if shapeProd > int64(nbytes) {
			prod = -1 // past the buffer, whatever the item size
		} else {
			prod *= int(shapeProd)
		}
		if prod != nbytes {
			return Value{}, raise("TypeError", "memoryview: product(shape) * itemsize != buffer size")
		}
	} else {
		if nbytes%size != 0 {
			return Value{}, raise("TypeError", "memoryview: length is not a multiple of itemsize")
		}
		newShape = []int{nbytes / size}
	}
	newStrides := make([]int, len(newShape))
	acc := size
	for d := len(newShape) - 1; d >= 0; d-- {
		newStrides[d] = acc
		acc *= newShape[d]
	}
	fv, err := r.newStr(code)
	if err != nil {
		return Value{}, err
	}
	return r.mvMake(r.field(ref, mvObj), int(r.intField(ref, mvOff)), fv, size, r.intField(ref, mvRO) != 0, newShape, newStrides)
}

func memoryviewMethods() {
	tyMemoryview = typeIDs["memoryview"]
	typeKinds[tyMemoryview] = model.KMemView
	def("memoryview", 0, nil)
	defKw(0, "memoryview", []string{"object"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("memoryview", args, 0, 1); err != nil {
			return Value{}, err
		}
		obj, ok := kw["object"]
		if len(args) == 1 {
			obj, ok = args[0], true
		}
		if !ok {
			return Value{}, raise("TypeError", "memoryview() missing required argument 'object' (pos 1)")
		}
		return r.newMemView(obj)
	})
	mv := func(name string, fn func(r *Runtime, v Value, args []Value) (Value, error)) {
		def(name, model.KMemView, func(r *Runtime, args []Value) (Value, error) { return fn(r, args[0], args[1:]) })
	}
	mv("tobytes", func(r *Runtime, v Value, args []Value) (Value, error) {
		b, err := r.mvToBytes(v)
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(string(b))
	})
	mv("tolist", func(r *Runtime, v Value, args []Value) (Value, error) { return r.mvToList(v) })
	mvHex, mvHexKw := hexMethod(func(r *Runtime, v Value) (string, error) {
		b, err := r.mvToBytes(v)
		return string(b), err
	})
	def("hex", model.KMemView, mvHex)
	builtins[methods[methodKey{model.KMemView, "hex"}]].kw = mvHexKw
	mv("release", func(r *Runtime, v Value, args []Value) (Value, error) { return None, r.mvReleaseChecked(v) })
	mv("__enter__", func(r *Runtime, v Value, args []Value) (Value, error) { return v, r.mvCheck(v) })
	mv("__exit__", func(r *Runtime, v Value, args []Value) (Value, error) { return None, r.mvReleaseChecked(v) })
	mv("toreadonly", func(r *Runtime, v Value, args []Value) (Value, error) {
		c, err := r.newMemView(v)
		if err == nil {
			r.setIntField(r.mvRef(c), mvRO, 1)
		}
		return c, err
	})
	mv("cast", func(r *Runtime, v Value, args []Value) (Value, error) {
		if err := arity("cast", args, 1, 2); err != nil {
			return Value{}, err
		}
		return r.mvCast(v, args)
	})
	mv("__len__", func(r *Runtime, v Value, args []Value) (Value, error) {
		n, err := r.length(v)
		return Int(int64(n)), err
	})
	mv("__buffer__", func(r *Runtime, v Value, args []Value) (Value, error) {
		if err := bufferWrapperArgs(append([]Value{v}, args...)); err != nil {
			return Value{}, err
		}
		flags, err := r.bufferFlags(args[0])
		if err != nil {
			return Value{}, err
		}
		return r.exporterView(v, flags)
	})
	mv("__release_buffer__", func(r *Runtime, v Value, args []Value) (Value, error) {
		return r.releaseBuffer(append([]Value{v}, args...))
	})
}

// mvAttr is a memoryview's attribute name.
func (r *Runtime) mvAttr(v Value, name string) (Value, bool, error) {
	ref := r.mvRef(v)
	switch name {
	case "obj", "nbytes", "readonly", "itemsize", "format", "ndim", "shape", "strides", "suboffsets",
		"c_contiguous", "f_contiguous", "contiguous":
	default:
		return Value{}, false, nil
	}
	if err := r.mvCheck(v); err != nil {
		return Value{}, true, err
	}
	shape := r.mvInts(r.field(ref, mvShape))
	strides := r.mvInts(r.field(ref, mvStrides))
	item := int(r.intField(ref, mvItem))
	cContig := true
	acc := item
	for d := len(shape) - 1; d >= 0; d-- {
		if shape[d] > 1 && strides[d] != acc {
			cContig = false
		}
		acc *= shape[d]
	}
	switch name {
	case "obj":
		return r.field(ref, mvObj), true, nil
	case "nbytes":
		return Int(int64(acc)), true, nil
	case "readonly":
		return Bool(r.intField(ref, mvRO) != 0), true, nil
	case "itemsize":
		return Int(int64(item)), true, nil
	case "format":
		return r.field(ref, mvFmt), true, nil
	case "ndim":
		return Int(int64(len(shape))), true, nil
	case "shape":
		return r.field(ref, mvShape), true, nil
	case "strides":
		return r.field(ref, mvStrides), true, nil
	case "suboffsets":
		t, err := r.newTuple(nil)
		return t, true, err
	case "c_contiguous", "contiguous":
		return Bool(cContig), true, nil
	}
	return Bool(cContig && len(shape) <= 1), true, nil
}

// mvEqual is == with a view operand: the same shape and equal items, the other side any buffer.
func (r *Runtime) mvEqual(a, b Value) (bool, error) {
	views := [2]Value{a, b}
	for i, x := range views {
		if x.Kind == model.KMemView {
			if r.intField(r.mvRef(x), mvReleased) != 0 {
				return a == b, nil
			}
			continue
		}
		if !isBytesLike(x) && !r.isBuffer(x) {
			return false, nil
		}
		v, err := r.newMemView(x)
		if err != nil {
			return false, err
		}
		defer r.mvRelease(v)
		views[i] = v
	}
	la, err := r.mvToList(views[0])
	if err != nil {
		return false, err
	}
	lb, err := r.mvToList(views[1])
	if err != nil {
		return false, err
	}
	return r.equal(la, lb)
}

// mvHash is hash() of a read-only view of a byte format: its bytes' hash.
func (r *Runtime) mvHash(v Value) (uint64, error) {
	if err := r.mvCheck(v); err != nil {
		return 0, err
	}
	if r.intField(r.mvRef(v), mvRO) == 0 {
		return 0, raise("ValueError", "cannot hash writable memoryview object")
	}
	if f := r.mvFormat(v); f != "B" && f != "b" && f != "c" {
		return 0, raise("ValueError", "memoryview: hashing is restricted to formats 'B', 'b' or 'c'")
	}
	b, err := r.mvToBytes(v)
	if err != nil {
		return 0, err
	}
	bv, err := r.newBytes(string(b))
	if err != nil {
		return 0, err
	}
	return r.hash(bv)
}
