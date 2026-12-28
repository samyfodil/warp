package runtime

import (
	"encoding/binary"
	"fmt"
	"hash/adler32"
	"hash/crc32"
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/zlib"
)

// The zlib module is docs/56 §7.75: Modules/zlibmodule.c over internal/zlib, a port of zlib 1.3, so
// its streams, messages and copies are CPython's over zlib 1.3. A stream's zlib state is a bytes
// cell of its record, bound afresh on each call because the arena backing may move: the memory cap
// covers it and copy() copies bytes. The GIL stays held while zlib runs, which also serializes what
// CPython's per-object lock does.

// The fields of a zlib object's record. Compress uses the first two; _ZlibDecompressor keeps its
// pending input (zst.next_in, None for NULL) where Decompress keeps unconsumed_tail.
const (
	zfState      = iota // the zlib state, None once the stream is ended
	zfMsg               // zst.msg kept when the state goes, None for NULL
	zfUnused            // unused_data
	zfTail              // unconsumed_tail, or the pending input
	zfEOF               // eof
	zfZdict             // zdict, None for NULL
	zfNeedsInput        // needs_input
)

const zlibDefBufSize = 16 * 1024

var zlibBlockSizes = [...]int{32 << 10, 64 << 10, 256 << 10, 1 << 20, 4 << 20, 8 << 20, 16 << 20, 16 << 20,
	32 << 20, 32 << 20, 32 << 20, 32 << 20, 64 << 20, 64 << 20, 128 << 20, 128 << 20, 256 << 20}

// zlibOut is _BlocksOutputBuffer: output in blocks of CPython's sizes, so zlib sees the avail_out
// CPython gives it (deflate's stored blocks depend on it).
type zlibOut struct {
	buf       []byte
	n         int // bytes written
	blocks    int
	allocated int
	max       int // max_length, -1 for none
}

func (r *Runtime) zlibOutInit(maxLength int) (*zlibOut, error) {
	block := zlibBlockSizes[0]
	if 0 <= maxLength && maxLength < block {
		block = maxLength
	}
	if block > r.opts.MemCap {
		return nil, raise("MemoryError", "")
	}
	return &zlibOut{buf: make([]byte, block), blocks: 1, allocated: block, max: maxLength}, nil
}

func (r *Runtime) zlibOutInitSize(size int) (*zlibOut, error) {
	if size > r.opts.MemCap {
		return nil, raise("MemoryError", "Unable to allocate output buffer.")
	}
	return &zlibOut{buf: make([]byte, size), blocks: 1, allocated: size, max: -1}, nil
}

func (o *zlibOut) grow(r *Runtime) error {
	block := zlibBlockSizes[min(o.blocks, len(zlibBlockSizes)-1)]
	if o.max >= 0 {
		block = min(block, o.max-o.allocated)
	}
	if o.allocated+block > r.opts.MemCap {
		return raise("MemoryError", "Unable to allocate output buffer.")
	}
	o.buf = slices.Grow(o.buf[:o.allocated], block)[:o.allocated+block]
	o.allocated += block
	o.blocks++
	return nil
}

func (o *zlibOut) avail() []byte { return o.buf[o.n:o.allocated] }

func (o *zlibOut) finish(r *Runtime) (Value, error) { return r.newBytes(string(o.buf[:o.n])) }

// zlibStateCell allocates a zeroed state cell of n bytes.
func (r *Runtime) zlibStateCell(n int) (Value, error) {
	ref, err := r.m.AllocStringN(value.TagString, uint32(n), uint32(n))
	if err != nil {
		return Value{}, err
	}
	clear(r.m.Body(ref)[mem.StringHeaderSize : mem.StringHeaderSize+n])
	return r.held(Value{Kind: model.KBytes, Payload: uint64(ref)}), nil
}

// zlibBuf is a state cell's bytes at the arena's current address.
func (r *Runtime) zlibBuf(cell Value) []byte {
	b := r.m.Body(mem.Ref(cell.Payload))
	return b[mem.StringHeaderSize : mem.StringHeaderSize+int(binary.LittleEndian.Uint32(b))]
}

func (r *Runtime) zlibDeflater(st mem.Ref) *zlib.Deflater {
	if c := r.ioField(st, zfState); c.Kind != model.KNone {
		return zlib.BindDeflater(r.zlibBuf(c))
	}
	return nil
}

func (r *Runtime) zlibInflater(st mem.Ref) *zlib.Inflater {
	if c := r.ioField(st, zfState); c.Kind != model.KNone {
		return zlib.BindInflater(r.zlibBuf(c))
	}
	return nil
}

// zlibEnd is deflateEnd or inflateEnd: the state goes, its message stays in the z_stream.
func (r *Runtime) zlibEnd(st mem.Ref, msg string) error {
	m := None
	if msg != "" {
		var err error
		if m, err = r.newStr(msg); err != nil {
			return err
		}
	}
	r.ioSetField(st, zfState, None)
	r.ioSetField(st, zfMsg, m)
	return nil
}

// zlibMsg is zst.msg: the live stream's message, or the one an ended stream kept.
func (r *Runtime) zlibMsg(st mem.Ref, msg string) string {
	if r.ioField(st, zfState).Kind != model.KNone {
		return msg
	}
	if m := r.ioField(st, zfMsg); m.Kind != model.KNone {
		return r.m.ReadString(mem.Ref(m.Payload))
	}
	return ""
}

// zlibError is zlib_error: zlib.error for code err while doing what, with zlib's message.
func (r *Runtime) zlibError(err int, what, msg string) error {
	if msg == "" {
		switch err {
		case zlib.BufError:
			msg = "incomplete or truncated stream"
		case zlib.StreamError:
			msg = "inconsistent stream state"
		case zlib.DataError:
			msg = "invalid input data"
		}
	}
	if msg == "" {
		return r.zlibRaise("Error %d %s", err, what)
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return r.zlibRaise("Error %d %s: %s", err, what, msg)
}

func (r *Runtime) zlibRaise(format string, a ...any) error {
	msg, err := r.newStr(fmt.Sprintf(format, a...))
	if err != nil {
		return err
	}
	exc, err := r.call(r.hostClasses["zlib.error"], []Value{msg})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

// zlibBuffer is a Py_buffer argument (PyBUF_SIMPLE): bytes, bytearray or a C-contiguous memoryview.
func (r *Runtime) zlibBuffer(v Value) ([]byte, error) {
	if u := r.unwrap(v); u.Kind == model.KMemView {
		if err := r.mvCheck(u); err != nil {
			return nil, err
		}
		if c, ok, err := r.mvAttr(u, "c_contiguous"); err != nil {
			return nil, err
		} else if ok && !truthyBool(c) {
			return nil, raise("BufferError", "memoryview: underlying buffer is not C-contiguous")
		}
	}
	return r.ioBuffer(v, "")
}

func truthyBool(v Value) bool { return v.Kind == model.KBool && v.Payload != 0 }

func zlibFn(name string, p *clinicParser, minpos, maxpos int, fn func(r *Runtime, a []Value) (Value, error)) {
	impl := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := p.unpack(args, kwn, kwv, minpos, maxpos)
		if err != nil {
			return Value{}, err
		}
		return fn(r, a)
	}
	id := modFn("zlib", name, func(r *Runtime, args []Value) (Value, error) { return impl(r, args, nil, nil) })
	builtins[id].kw = impl
}

// zlibMethod registers a method of a zlib class whose arguments (after self) p parses.
func zlibMethod(cls, name string, p *clinicParser, minpos, maxpos int, fn func(r *Runtime, self Value, a []Value) (Value, error)) {
	ioKw(cls, name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "descriptor '%s' of '%s' object needs an argument", name, cls)
		}
		a, err := p.unpack(args[1:], kwn, kwv, minpos, maxpos)
		if err != nil {
			return Value{}, err
		}
		return fn(r, args[0], a)
	})
}

// zlibNoArgs registers a METH_METHOD method that takes no arguments, as copy() and __copy__().
func zlibNoArgs(cls, name string, fn func(r *Runtime, self Value) (Value, error)) {
	ioKw(cls, name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "descriptor '%s' of '%s' object needs an argument", name, cls)
		}
		if len(args) > 1 || len(kwn) > 0 {
			return Value{}, raise("TypeError", "%s() takes no arguments", name)
		}
		return fn(r, args[0])
	})
}

// zlibSelf is self's record, or the TypeError a method descriptor raises for another type.
func (r *Runtime) zlibSelf(self Value, kind int, method string) (mem.Ref, error) {
	if st, k, ok := r.ioKind(self); ok && k == kind {
		return st, nil
	}
	cls := map[int]string{ioZComp: "zlib.Compress", ioZDecomp: "zlib.Decompress", ioZDecompressor: "zlib._ZlibDecompressor"}[kind]
	return 0, raise("TypeError", "descriptor '%s' for '%s' objects doesn't apply to a '%s' object", method, cls, r.typeName(self))
}

func lazyInit118() {
	checksum := func(name string, dflt uint32, update func(uint32, []byte) uint32) {
		modFn("zlib", name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return Value{}, checkPositional(name, len(args), 1, 2)
			}
			data, err := r.zlibBuffer(args[0])
			if err != nil {
				return Value{}, err
			}
			v := dflt
			if len(args) == 2 {
				if v, err = r.clinicUintMask(args[1]); err != nil {
					return Value{}, err
				}
			}
			return Int(int64(update(v, data))), nil
		})
	}
	checksum("adler32", 1, zlibAdler32)
	checksum("crc32", 0, func(v uint32, b []byte) uint32 { return crc32.Update(v, crc32.IEEETable, b) })

	zlibFn("compress", &clinicParser{"compress", 1, []string{"level", "wbits"}}, 1, 3, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.zlibBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		level, wbits := zlib.DefaultCompression, zlib.MaxWBits
		if a[1].Kind != 0 {
			if level, err = r.clinicInt(a[1]); err != nil {
				return Value{}, err
			}
		}
		if a[2].Kind != 0 {
			if wbits, err = r.clinicInt(a[2]); err != nil {
				return Value{}, err
			}
		}
		out, err := r.zlibOutInit(-1)
		if err != nil {
			return Value{}, err
		}
		size, ret := zlib.DeflaterSize(level, zlib.Deflated, wbits, zlib.DefMemLevel, zlib.DefaultStrategy)
		if ret != zlib.OK {
			return Value{}, r.zlibRaise("Bad compression level")
		}
		d := zlib.NewDeflater(make([]byte, size), level, zlib.Deflated, wbits, zlib.DefMemLevel, zlib.DefaultStrategy)
		for {
			if len(out.avail()) == 0 {
				if err := out.grow(r); err != nil {
					return Value{}, err
				}
			}
			nin, nout, ret := d.Deflate(data, out.avail(), zlib.Finish)
			data = data[nin:]
			full := nout == len(out.avail())
			out.n += nout
			if ret == zlib.StreamError {
				return Value{}, r.zlibError(ret, "while compressing data", d.Msg())
			}
			if !full {
				break
			}
		}
		return out.finish(r)
	})

	zlibFn("decompress", &clinicParser{"decompress", 1, []string{"wbits", "bufsize"}}, 1, 3, func(r *Runtime, a []Value) (Value, error) {
		data, err := r.zlibBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		wbits, bufsize := zlib.MaxWBits, zlibDefBufSize
		if a[1].Kind != 0 {
			if wbits, err = r.clinicInt(a[1]); err != nil {
				return Value{}, err
			}
		}
		if a[2].Kind != 0 {
			if bufsize, err = r.clinicSsize(a[2]); err != nil {
				return Value{}, err
			}
		}
		if bufsize < 0 {
			return Value{}, raise("ValueError", "bufsize must be non-negative")
		}
		bufsize = max(bufsize, 1)
		out, err := r.zlibOutInitSize(bufsize)
		if err != nil {
			return Value{}, err
		}
		size, ret := zlib.InflaterSize(wbits)
		if ret != zlib.OK {
			return Value{}, r.zlibError(ret, "while preparing to decompress data", "")
		}
		s := zlib.NewInflater(make([]byte, size), wbits)
		var nin, nout int
		for {
			if len(out.avail()) == 0 {
				if err := out.grow(r); err != nil {
					return Value{}, err
				}
			}
			nin, nout, ret = s.Inflate(data, out.avail(), zlib.Finish)
			data = data[nin:]
			full := nout == len(out.avail())
			out.n += nout
			switch ret {
			case zlib.OK, zlib.BufError, zlib.StreamEnd:
			default:
				return Value{}, r.zlibError(ret, "while decompressing data", s.Msg())
			}
			if !full {
				break
			}
		}
		if ret != zlib.StreamEnd {
			return Value{}, r.zlibError(ret, "while decompressing data", s.Msg())
		}
		return out.finish(r)
	})

	zlibFn("compressobj", &clinicParser{"compressobj", 0, []string{"level", "method", "wbits", "memLevel", "strategy", "zdict"}}, 0, 6, func(r *Runtime, a []Value) (Value, error) {
		p := [5]int{zlib.DefaultCompression, zlib.Deflated, zlib.MaxWBits, zlib.DefMemLevel, zlib.DefaultStrategy}
		for i := range p {
			if a[i].Kind != 0 {
				var err error
				if p[i], err = r.clinicInt(a[i]); err != nil {
					return Value{}, err
				}
			}
		}
		var zdict []byte
		if a[5].Kind != 0 {
			var err error
			if zdict, err = r.zlibBuffer(a[5]); err != nil {
				return Value{}, err
			}
		}
		size, ret := zlib.DeflaterSize(p[0], p[1], p[2], p[3], p[4])
		if ret != zlib.OK {
			return Value{}, raise("ValueError", "Invalid initialization option")
		}
		cell, err := r.zlibStateCell(size)
		if err != nil {
			return Value{}, err
		}
		d := zlib.NewDeflater(r.zlibBuf(cell), p[0], p[1], p[2], p[3], p[4])
		if a[5].Kind != 0 {
			if ret := d.SetDictionary(zdict); ret == zlib.StreamError {
				return Value{}, raise("ValueError", "Invalid dictionary")
			} else if ret != zlib.OK {
				return Value{}, raise("ValueError", "deflateSetDictionary()")
			}
		}
		return r.ioNew(r.hostClasses["zlib.Compress"], ioZComp, cell, None)
	})

	zlibFn("decompressobj", &clinicParser{"decompressobj", 0, []string{"wbits", "zdict"}}, 0, 2, func(r *Runtime, a []Value) (Value, error) {
		wbits := zlib.MaxWBits
		if a[0].Kind != 0 {
			var err error
			if wbits, err = r.clinicInt(a[0]); err != nil {
				return Value{}, err
			}
		}
		zdict := None
		if a[1].Kind != 0 {
			if u := r.unwrap(a[1]); !isBytesLike(u) && u.Kind != model.KMemView && !r.isBuffer(u) {
				return Value{}, raise("TypeError", "zdict argument must support the buffer protocol")
			}
			zdict = a[1]
		}
		size, ret := zlib.InflaterSize(wbits)
		if ret != zlib.OK {
			return Value{}, raise("ValueError", "Invalid initialization option")
		}
		obj, err := r.zlibInflateObj(r.hostClasses["zlib.Decompress"], ioZDecomp, size, wbits, zdict)
		if err != nil {
			return Value{}, err
		}
		return obj, nil
	})

	compress := "zlib.Compress"
	zlibMethod(compress, "compress", &clinicParser{"compress", 1, nil}, 1, 1, func(r *Runtime, self Value, a []Value) (Value, error) {
		st, err := r.zlibSelf(self, ioZComp, "compress")
		if err != nil {
			return Value{}, err
		}
		data, err := r.zlibBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		out, err := r.zlibOutInit(-1)
		if err != nil {
			return Value{}, err
		}
		d := r.zlibDeflater(st)
		for {
			if len(out.avail()) == 0 {
				if err := out.grow(r); err != nil {
					return Value{}, err
				}
				d = r.zlibDeflater(st)
			}
			if d == nil {
				return Value{}, r.zlibError(zlib.StreamError, "while compressing data", r.zlibMsg(st, ""))
			}
			nin, nout, ret := d.Deflate(data, out.avail(), zlib.NoFlush)
			data = data[nin:]
			full := nout == len(out.avail())
			out.n += nout
			if ret == zlib.StreamError {
				return Value{}, r.zlibError(ret, "while compressing data", d.Msg())
			}
			if !full {
				break
			}
		}
		return out.finish(r)
	})
	zlibMethod(compress, "flush", &clinicParser{"flush", 1, nil}, 0, 1, func(r *Runtime, self Value, a []Value) (Value, error) {
		st, err := r.zlibSelf(self, ioZComp, "flush")
		if err != nil {
			return Value{}, err
		}
		mode := zlib.Finish
		if a[0].Kind != 0 {
			if mode, err = r.clinicInt(a[0]); err != nil {
				return Value{}, err
			}
		}
		if mode == zlib.NoFlush {
			return r.newBytes("")
		}
		out, err := r.zlibOutInit(-1)
		if err != nil {
			return Value{}, err
		}
		d := r.zlibDeflater(st)
		var ret int
		for {
			if len(out.avail()) == 0 {
				if err := out.grow(r); err != nil {
					return Value{}, err
				}
				d = r.zlibDeflater(st)
			}
			if d == nil {
				return Value{}, r.zlibError(zlib.StreamError, "while flushing", r.zlibMsg(st, ""))
			}
			var nout int
			_, nout, ret = d.Deflate(nil, out.avail(), mode)
			full := nout == len(out.avail())
			out.n += nout
			if ret == zlib.StreamError {
				return Value{}, r.zlibError(ret, "while flushing", d.Msg())
			}
			if !full {
				break
			}
		}
		if ret == zlib.StreamEnd && mode == zlib.Finish {
			if err := r.zlibEnd(st, d.Msg()); err != nil {
				return Value{}, err
			}
		} else if ret != zlib.OK && ret != zlib.BufError {
			return Value{}, r.zlibError(ret, "while flushing", d.Msg())
		}
		return out.finish(r)
	})
	compCopy := func(r *Runtime, self Value) (Value, error) {
		st, err := r.zlibSelf(self, ioZComp, "copy")
		if err != nil {
			return Value{}, err
		}
		return r.zlibCopy(st, r.hostClasses[compress], ioZComp, "compression")
	}
	zlibNoArgs(compress, "copy", compCopy)
	zlibNoArgs(compress, "__copy__", compCopy)
	zlibMethod(compress, "__deepcopy__", &clinicParser{"__deepcopy__", 1, nil}, 1, 1, func(r *Runtime, self Value, a []Value) (Value, error) {
		return compCopy(r, self)
	})

	decompress := "zlib.Decompress"
	zlibMethod(decompress, "decompress", &clinicParser{"decompress", 1, []string{"max_length"}}, 1, 2, func(r *Runtime, self Value, a []Value) (Value, error) {
		st, err := r.zlibSelf(self, ioZDecomp, "decompress")
		if err != nil {
			return Value{}, err
		}
		data, err := r.zlibBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		maxLength := 0
		if a[1].Kind != 0 {
			if maxLength, err = r.clinicSsize(a[1]); err != nil {
				return Value{}, err
			}
		}
		if maxLength < 0 {
			return Value{}, raise("ValueError", "max_length must be non-negative")
		}
		if maxLength == 0 {
			maxLength = -1
		}
		out, err := r.zlibOutInit(maxLength)
		if err != nil {
			return Value{}, err
		}
		in := data
		ret := zlib.OK
	loop:
		for {
			s := r.zlibInflater(st)
			if len(out.avail()) == 0 {
				if out.n == maxLength {
					break
				}
				if err := out.grow(r); err != nil {
					return Value{}, err
				}
				s = r.zlibInflater(st)
			}
			var nin, nout int
			if s == nil {
				ret = zlib.StreamError
			} else {
				nin, nout, ret = s.Inflate(in, out.avail(), zlib.SyncFlush)
			}
			in = in[nin:]
			full := nout == len(out.avail())
			out.n += nout
			switch ret {
			case zlib.OK, zlib.BufError, zlib.StreamEnd:
			default:
				if ret == zlib.NeedDict && r.ioField(st, zfZdict).Kind != model.KNone {
					if err := r.zlibSetInflateDict(st); err != nil {
						return Value{}, err
					}
					continue
				}
				break loop
			}
			if !full {
				break
			}
		}
		if err := r.zlibSaveUnconsumed(st, data, in, ret); err != nil {
			return Value{}, err
		}
		if ret == zlib.StreamEnd {
			r.ioSetField(st, zfEOF, Bool(true))
		} else if ret != zlib.OK && ret != zlib.BufError {
			return Value{}, r.zlibError(ret, "while decompressing data", r.zlibInflateMsg(st))
		}
		return out.finish(r)
	})
	zlibMethod(decompress, "flush", &clinicParser{"flush", 1, nil}, 0, 1, func(r *Runtime, self Value, a []Value) (Value, error) {
		st, err := r.zlibSelf(self, ioZDecomp, "flush")
		if err != nil {
			return Value{}, err
		}
		length := zlibDefBufSize
		if a[0].Kind != 0 {
			if length, err = r.clinicSsize(a[0]); err != nil {
				return Value{}, err
			}
		}
		if length <= 0 {
			return Value{}, raise("ValueError", "length must be greater than zero")
		}
		data := []byte(r.bytesOf(r.ioField(st, zfTail)))
		out, err := r.zlibOutInitSize(length)
		if err != nil {
			return Value{}, err
		}
		in := data
		var ret int
	loop:
		for {
			if len(out.avail()) == 0 {
				if err := out.grow(r); err != nil {
					return Value{}, err
				}
			}
			s := r.zlibInflater(st)
			var nin, nout int
			if s == nil {
				ret = zlib.StreamError
			} else {
				nin, nout, ret = s.Inflate(in, out.avail(), zlib.Finish)
			}
			in = in[nin:]
			full := nout == len(out.avail())
			out.n += nout
			switch ret {
			case zlib.OK, zlib.BufError, zlib.StreamEnd:
			default:
				break loop
			}
			if !full && ret != zlib.NeedDict {
				break
			}
		}
		if err := r.zlibSaveUnconsumed(st, data, in, ret); err != nil {
			return Value{}, err
		}
		if ret == zlib.StreamEnd {
			r.ioSetField(st, zfEOF, Bool(true))
			if err := r.zlibEnd(st, r.zlibInflater(st).Msg()); err != nil {
				return Value{}, err
			}
		}
		return out.finish(r)
	})
	decompCopy := func(r *Runtime, self Value) (Value, error) {
		st, err := r.zlibSelf(self, ioZDecomp, "copy")
		if err != nil {
			return Value{}, err
		}
		return r.zlibCopy(st, r.hostClasses[decompress], ioZDecomp, "decompression")
	}
	zlibNoArgs(decompress, "copy", decompCopy)
	zlibNoArgs(decompress, "__copy__", decompCopy)
	zlibMethod(decompress, "__deepcopy__", &clinicParser{"__deepcopy__", 1, nil}, 1, 1, func(r *Runtime, self Value, a []Value) (Value, error) {
		return decompCopy(r, self)
	})
	decompMember := func(name string, f int) {
		ioMember(decompress, name, func(r *Runtime, self Value) (Value, error) {
			st, err := r.zlibSelf(self, ioZDecomp, name)
			if err != nil {
				return Value{}, err
			}
			return r.ioField(st, f), nil
		})
	}
	decompMember("unused_data", zfUnused)
	decompMember("unconsumed_tail", zfTail)
	decompMember("eof", zfEOF)

	zd := "zlib._ZlibDecompressor"
	ioKw(zd, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "_ZlibDecompressor.__new__(): not enough arguments")
		}
		cls := args[0]
		args = args[1:]
		if len(args)+len(kwn) > 2 {
			return Value{}, raise("TypeError", "_ZlibDecompressor() takes at most 2 arguments (%d given)", len(args)+len(kwn))
		}
		a := make([]Value, 2)
		copy(a, args)
		for i, k := range kwn {
			j := indexOf([]string{"wbits", "zdict"}, k)
			if j < 0 {
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for _ZlibDecompressor()", k)
			}
			if j < len(args) {
				return Value{}, raise("TypeError", "argument for _ZlibDecompressor() given by name ('%s') and position (%d)", k, j+1)
			}
			a[j] = kwv[i]
		}
		wbits := zlib.MaxWBits
		if a[0].Kind != 0 {
			var err error
			if wbits, err = r.cIntArg(a[0]); err != nil {
				return Value{}, err
			}
		}
		zdict := None
		if a[1].Kind != 0 {
			zdict = a[1]
		}
		size, ret := zlib.InflaterSize(wbits)
		if ret != zlib.OK {
			return Value{}, raise("ValueError", "Invalid initialization option")
		}
		return r.zlibInflateObj(cls, ioZDecompressor, size, wbits, zdict)
	})
	zlibMethod(zd, "decompress", &clinicParser{"decompress", 0, []string{"data", "max_length"}}, 1, 2, func(r *Runtime, self Value, a []Value) (Value, error) {
		st, err := r.zlibSelf(self, ioZDecompressor, "decompress")
		if err != nil {
			return Value{}, err
		}
		data, err := r.zlibBuffer(a[0])
		if err != nil {
			return Value{}, err
		}
		maxLength := -1
		if a[1].Kind != 0 {
			if maxLength, err = r.clinicSsize(a[1]); err != nil {
				return Value{}, err
			}
		}
		if truthyBool(r.ioField(st, zfEOF)) {
			return Value{}, raise("EOFError", "End of stream already reached")
		}
		return r.zlibDecompressorRun(self, st, data, maxLength)
	})
	zdMember := func(name string, f int) {
		ioMember(zd, name, func(r *Runtime, self Value) (Value, error) {
			st, err := r.zlibSelf(self, ioZDecompressor, name)
			if err != nil {
				return Value{}, err
			}
			return r.ioField(st, f), nil
		})
	}
	zdMember("eof", zfEOF)
	zdMember("unused_data", zfUnused)
	zdMember("needs_input", zfNeedsInput)

	spec("zlib").consts = func(r *Runtime) ([]moduleConst, error) {
		bases, err := r.newTuple([]Value{typeValue(typeIDs["Exception"])})
		if err != nil {
			return nil, err
		}
		errCls, err := r.goClassBases("zlib", "error", bases, nil)
		if err != nil {
			return nil, err
		}
		r.hold(errCls)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(errCls)
		r.hostClasses["zlib.error"] = errCls
		var zdCls Value
		for _, name := range []string{"Compress", "Decompress", "_ZlibDecompressor"} {
			full := "zlib." + name
			cls, err := r.goClass("zlib", name, typeValue(tyObject), ioMembers[full])
			if err != nil {
				return nil, err
			}
			r.hold(cls)
			if err := r.addNativeAttrs(cls, ioPropIDs[full]); err != nil {
				return nil, err
			}
			r.forever(cls)
			r.hostClasses[full] = cls
			r.markFinal(cls, full)
			if err := r.markNoDict(cls); err != nil {
				return nil, err
			}
			if name != "_ZlibDecompressor" {
				r.markNoNew(cls)
			} else {
				zdCls = cls
			}
		}
		out := []moduleConst{{"error", errCls}, {"_ZlibDecompressor", zdCls}}
		for _, c := range []struct {
			name string
			v    int
		}{
			{"MAX_WBITS", zlib.MaxWBits}, {"DEFLATED", zlib.Deflated}, {"DEF_MEM_LEVEL", zlib.DefMemLevel},
			{"DEF_BUF_SIZE", zlibDefBufSize}, {"Z_NO_COMPRESSION", zlib.NoCompression}, {"Z_BEST_SPEED", zlib.BestSpeed},
			{"Z_BEST_COMPRESSION", zlib.BestCompression}, {"Z_DEFAULT_COMPRESSION", zlib.DefaultCompression},
			{"Z_FILTERED", zlib.Filtered}, {"Z_HUFFMAN_ONLY", zlib.HuffmanOnly}, {"Z_RLE", zlib.RLE}, {"Z_FIXED", zlib.Fixed},
			{"Z_DEFAULT_STRATEGY", zlib.DefaultStrategy}, {"Z_NO_FLUSH", zlib.NoFlush}, {"Z_PARTIAL_FLUSH", zlib.PartialFlush},
			{"Z_SYNC_FLUSH", zlib.SyncFlush}, {"Z_FULL_FLUSH", zlib.FullFlush}, {"Z_FINISH", zlib.Finish},
			{"Z_BLOCK", zlib.Block}, {"Z_TREES", zlib.Trees},
		} {
			out = append(out, moduleConst{c.name, Int(int64(c.v))})
		}
		// CPython 3.12.3's Windows build bundles zlib 1.3.1, which makes 1.3's streams.
		zv := "1.3"
		if r.platform() == "windows" {
			zv = "1.3.1"
		}
		for _, c := range [][2]string{{"ZLIB_VERSION", zv}, {"ZLIB_RUNTIME_VERSION", zv}, {"__version__", "1.0"}} {
			v, err := r.newStr(c[1])
			if err != nil {
				return nil, err
			}
			r.hold(v)
			out = append(out, moduleConst{c[0], v})
		}
		return out, nil
	}
}

// zlibAdler32 is zlib's adler32() continuing from value.
func zlibAdler32(value uint32, b []byte) uint32 {
	if value == 1 {
		return adler32.Checksum(b)
	}
	const mod = 65521
	s1, s2 := value&0xffff, value>>16
	for len(b) > 0 {
		n := min(len(b), 5552)
		for _, c := range b[:n] {
			s1 += uint32(c)
			s2 += s1
		}
		s1 %= mod
		s2 %= mod
		b = b[n:]
	}
	return s2<<16 | s1
}

// zlibInflateObj makes a Decompress or _ZlibDecompressor: inflateInit2, then the dictionary for a
// raw stream.
func (r *Runtime) zlibInflateObj(cls Value, kind, size, wbits int, zdict Value) (Value, error) {
	cell, err := r.zlibStateCell(size)
	if err != nil {
		return Value{}, err
	}
	zlib.NewInflater(r.zlibBuf(cell), wbits)
	empty, err := r.newBytes("")
	if err != nil {
		return Value{}, err
	}
	var obj Value
	if kind == ioZDecomp {
		obj, err = r.ioNew(cls, kind, cell, None, empty, empty, Bool(false), zdict)
	} else {
		obj, err = r.ioNew(cls, kind, cell, None, empty, None, Bool(false), zdict, Bool(true))
	}
	if err != nil {
		return Value{}, err
	}
	r.hold(obj)
	if zdict.Kind != model.KNone && wbits < 0 {
		st, err := r.ioState(obj, kind, "__new__")
		if err != nil {
			return Value{}, err
		}
		if err := r.zlibSetInflateDict(st); err != nil {
			return Value{}, err
		}
	}
	return obj, nil
}

// zlibSetInflateDict is set_inflate_zdict.
func (r *Runtime) zlibSetInflateDict(st mem.Ref) error {
	zdict, err := r.ioBuffer(r.ioField(st, zfZdict), "")
	if err != nil {
		return err
	}
	s := r.zlibInflater(st)
	if s == nil {
		return r.zlibError(zlib.StreamError, "while setting zdict", r.zlibMsg(st, ""))
	}
	if ret := s.SetDictionary(zdict); ret != zlib.OK {
		return r.zlibError(ret, "while setting zdict", s.Msg())
	}
	return nil
}

func (r *Runtime) zlibInflateMsg(st mem.Ref) string {
	if s := r.zlibInflater(st); s != nil {
		return s.Msg()
	}
	return r.zlibMsg(st, "")
}

// zlibSaveUnconsumed is save_unconsumed_input: data was the input and in is what inflate left of it.
func (r *Runtime) zlibSaveUnconsumed(st mem.Ref, data, in []byte, ret int) error {
	availIn := len(in)
	if ret == zlib.StreamEnd && availIn > 0 {
		v, err := r.newBytes(r.bytesOf(r.ioField(st, zfUnused)) + string(in))
		if err != nil {
			return err
		}
		r.ioSetField(st, zfUnused, v)
		availIn = 0
	}
	if availIn > 0 || len(r.bytesOf(r.ioField(st, zfTail))) > 0 {
		v, err := r.newBytes(string(in))
		if err != nil {
			return err
		}
		r.ioSetField(st, zfTail, v)
	}
	return nil
}

// zlibCopy is deflateCopy or inflateCopy into a new object with self's other fields.
func (r *Runtime) zlibCopy(st mem.Ref, cls Value, kind int, what string) (Value, error) {
	src := r.ioField(st, zfState)
	if src.Kind == model.KNone {
		return Value{}, raise("ValueError", "Inconsistent stream state")
	}
	n := len(r.zlibBuf(src))
	cell, err := r.zlibStateCell(n)
	if err != nil {
		return Value{}, err
	}
	src = r.ioField(st, zfState)
	if kind == ioZComp {
		zlib.BindDeflater(r.zlibBuf(src)).CopyTo(r.zlibBuf(cell))
		return r.ioNew(cls, kind, cell, None)
	}
	zlib.BindInflater(r.zlibBuf(src)).CopyTo(r.zlibBuf(cell))
	return r.ioNew(cls, kind, cell, None, r.ioField(st, zfUnused), r.ioField(st, zfTail), r.ioField(st, zfEOF), r.ioField(st, zfZdict))
}

// zlibDecompressorRun is _ZlibDecompressor's decompress(): the pending input then data, through
// decompress_buf.
func (r *Runtime) zlibDecompressorRun(self Value, st mem.Ref, data []byte, maxLength int) (Value, error) {
	in := data
	if p := r.ioField(st, zfTail); p.Kind != model.KNone {
		in = append([]byte(r.bytesOf(p)), data...)
	}
	res, left, err := r.zlibDecompressBuf(st, in, maxLength)
	if err != nil {
		r.ioSetField(st, zfTail, None)
		return Value{}, err
	}
	r.hold(res)
	switch {
	case truthyBool(r.ioField(st, zfEOF)):
		r.ioSetField(st, zfNeedsInput, Bool(false))
		if len(left) > 0 {
			v, err := r.newBytes(string(left))
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, zfUnused, v)
		}
	case len(left) == 0:
		r.ioSetField(st, zfTail, None)
		r.ioSetField(st, zfNeedsInput, Bool(true))
	default:
		r.ioSetField(st, zfNeedsInput, Bool(false))
		v, err := r.newBytes(string(left))
		if err != nil {
			return Value{}, err
		}
		r.ioSetField(st, zfTail, v)
	}
	return res, nil
}

// zlibDecompressBuf is decompress_buf: at most maxLength bytes (any for a negative one) in a buffer
// that doubles from DEF_BUF_SIZE, or starts at maxLength up to 16 MiB; it returns what inflate left.
func (r *Runtime) zlibDecompressBuf(st mem.Ref, in []byte, maxLength int) (Value, []byte, error) {
	hardLimit, length := int(^uint(0)>>1), zlibDefBufSize
	if maxLength >= 0 && maxLength != hardLimit {
		hardLimit, length = maxLength, min(maxLength, 16<<20)
	}
	var buf []byte
	n := 0
	ret := zlib.OK
	for {
		if buf == nil {
			if length > r.opts.MemCap {
				return Value{}, nil, raise("MemoryError", "Insufficient memory for buffer allocation")
			}
			buf = make([]byte, length)
		} else if n == length {
			if length == hardLimit {
				break
			}
			newLength := hardLimit
			if length <= hardLimit>>1 {
				newLength = length << 1
			}
			if newLength > r.opts.MemCap {
				return Value{}, nil, raise("MemoryError", "Insufficient memory for buffer allocation")
			}
			buf = slices.Grow(buf, newLength-length)[:newLength]
			length = newLength
		}
		s := r.zlibInflater(st)
		nin, nout := 0, 0
		if s == nil {
			ret = zlib.StreamError
		} else {
			nin, nout, ret = s.Inflate(in, buf[n:length], zlib.SyncFlush)
		}
		in = in[nin:]
		n += nout
		if ret == zlib.NeedDict {
			return Value{}, nil, raise("SystemError", "<method 'decompress' of 'zlib._ZlibDecompressor' objects> returned NULL without setting an exception")
		}
		if n != length {
			break
		}
	}
	if ret == zlib.StreamEnd {
		r.ioSetField(st, zfEOF, Bool(true))
		if err := r.zlibEnd(st, r.zlibInflater(st).Msg()); err != nil {
			return Value{}, nil, err
		}
	} else if ret != zlib.OK && ret != zlib.BufError {
		return Value{}, nil, r.zlibError(ret, "while decompressing data", r.zlibInflateMsg(st))
	}
	v, err := r.newBytes(string(buf[:n]))
	return v, in, err
}

func init() { lazyInits = append(lazyInits, lazyInit118) }
