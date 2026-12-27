package runtime

import (
	"bytes"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// _io.BytesIO, as Modules/_io/bytesio.c: a bytearray buffer, a position that may pass its end (a
// write there zero-fills the gap), and getbuffer()'s views, which pin its size while they live.

// BytesIO's state fields.
const (
	bioBuf    = iota // a bytearray
	bioPos           // the position
	bioClosed        // 1 once closed
)

func (r *Runtime) bytesIOState(self Value, method string) (mem.Ref, mem.Ref, error) {
	st, err := r.ioState(self, ioBytes, method)
	if err != nil {
		return 0, 0, err
	}
	if r.ioInt(st, bioClosed) != 0 {
		return 0, 0, raise("ValueError", "I/O operation on closed file.")
	}
	return st, mem.Ref(r.ioField(st, bioBuf).Payload), nil
}

func lazyInit28() {
	ioNewDef("BytesIO", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "BytesIO.__new__(): not enough arguments")
		}
		buf, err := r.newByteArray("")
		if err != nil {
			return Value{}, err
		}
		return r.ioNew(args[0], ioBytes, buf, rawInt(0), rawInt(0))
	})
	ioKw("BytesIO", "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		init := None
		if len(args) > 2 {
			return Value{}, raise("TypeError", "BytesIO() takes at most 1 argument (%d given)", len(args)-1)
		}
		if len(args) == 2 {
			init = args[1]
		}
		for i, k := range kwn {
			if k != "initial_bytes" {
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for BytesIO()", k)
			}
			init = kwv[i]
		}
		st, err := r.ioState(args[0], ioBytes, "__init__")
		if err != nil {
			return Value{}, err
		}
		buf := r.ioField(st, bioBuf)
		if err := r.resizeCheck(buf); err != nil {
			return Value{}, err
		}
		var data []byte
		if init.Kind != model.KNone {
			if data, err = r.ioBuffer(init, ""); err != nil {
				return Value{}, err
			}
		}
		if err := r.baTruncate(mem.Ref(buf.Payload), 0); err != nil {
			return Value{}, err
		}
		if err := r.baWriteAt(mem.Ref(buf.Payload), 0, data); err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, bioPos, 0)
		r.ioSetInt(st, bioClosed, 0)
		return None, nil
	})
	ioDef("BytesIO", "getvalue", func(r *Runtime, args []Value) (Value, error) {
		_, buf, err := r.bytesIOState(args[0], "getvalue")
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(string(r.baSlice(buf, 0, r.baLen(buf))))
	})
	ioDef("BytesIO", "getbuffer", func(r *Runtime, args []Value) (Value, error) {
		st, _, err := r.bytesIOState(args[0], "getbuffer")
		if err != nil {
			return Value{}, err
		}
		return r.call(typeValue(tyMemoryview), []Value{r.ioField(st, bioBuf)})
	})
	for _, name := range []string{"read", "read1"} {
		ioDef("BytesIO", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 1, 2); err != nil {
				return Value{}, err
			}
			st, buf, err := r.bytesIOState(args[0], name)
			if err != nil {
				return Value{}, err
			}
			n, err := r.sizeArg(args, 1)
			if err != nil {
				return Value{}, err
			}
			pos, size := r.ioInt(st, bioPos), r.baLen(buf)
			avail := max(size-pos, 0)
			if n < 0 || n > avail {
				n = avail
			}
			out := r.baSlice(buf, pos, pos+n)
			r.ioSetInt(st, bioPos, pos+n)
			return r.newBytes(string(out))
		})
	}
	ioDef("BytesIO", "readline", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readline", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, buf, err := r.bytesIOState(args[0], "readline")
		if err != nil {
			return Value{}, err
		}
		limit, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(string(r.bytesIOLine(st, buf, limit)))
	})
	ioDef("BytesIO", "readlines", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readlines", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, buf, err := r.bytesIOState(args[0], "readlines")
		if err != nil {
			return Value{}, err
		}
		hint, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		var lines []Value
		total := 0
		for {
			line := r.bytesIOLine(st, buf, -1)
			if len(line) == 0 {
				break
			}
			v, err := r.newBytes(string(line))
			if err != nil {
				return Value{}, err
			}
			r.hold(v)
			lines = append(lines, v)
			if total += len(line); hint > 0 && total >= hint {
				break
			}
		}
		return r.newList(lines)
	})
	ioDef("BytesIO", "readinto", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readinto", args, 2, 2); err != nil {
			return Value{}, err
		}
		st, buf, err := r.bytesIOState(args[0], "readinto")
		if err != nil {
			return Value{}, err
		}
		pos, size := r.ioInt(st, bioPos), r.baLen(buf)
		n, err := r.writeInto(args[1], r.baSlice(buf, pos, max(pos, size)))
		if err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, bioPos, pos+n)
		return Int(int64(n)), nil
	})
	ioDef("BytesIO", "write", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("write", args, 2, 2); err != nil {
			return Value{}, err
		}
		st, buf, err := r.bytesIOState(args[0], "write")
		if err != nil {
			return Value{}, err
		}
		data, err := r.ioBuffer(args[1], "")
		if err != nil {
			return Value{}, err
		}
		if len(data) == 0 {
			return Int(0), nil
		}
		pos := r.ioInt(st, bioPos)
		if err := r.baWriteAt(buf, pos, data); err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, bioPos, pos+len(data))
		return Int(int64(len(data))), nil
	})
	ioDef("BytesIO", "seek", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("seek", args, 2, 3); err != nil {
			return Value{}, err
		}
		st, buf, err := r.bytesIOState(args[0], "seek")
		if err != nil {
			return Value{}, err
		}
		pos, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		whence := 0
		if len(args) == 3 {
			if whence, err = r.sizeArg(args, 2); err != nil {
				return Value{}, err
			}
		}
		switch whence {
		case 0:
			if pos < 0 {
				return Value{}, raise("ValueError", "negative seek value %d", pos)
			}
		case 1:
			pos += r.ioInt(st, bioPos)
		case 2:
			pos += r.baLen(buf)
		default:
			return Value{}, raise("ValueError", "invalid whence (%d, should be 0, 1 or 2)", whence)
		}
		pos = max(pos, 0)
		r.ioSetInt(st, bioPos, pos)
		return Int(int64(pos)), nil
	})
	ioDef("BytesIO", "tell", func(r *Runtime, args []Value) (Value, error) {
		st, _, err := r.bytesIOState(args[0], "tell")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(r.ioInt(st, bioPos))), nil
	})
	ioDef("BytesIO", "truncate", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("truncate", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, buf, err := r.bytesIOState(args[0], "truncate")
		if err != nil {
			return Value{}, err
		}
		size := r.ioInt(st, bioPos)
		if len(args) == 2 && args[1].Kind != model.KNone {
			if size, err = r.sizeArg(args, 1); err != nil {
				return Value{}, err
			}
			if size < 0 {
				return Value{}, raise("ValueError", "negative size value %d", size)
			}
		}
		return Int(int64(size)), r.baTruncate(buf, size)
	})
	for _, name := range []string{"readable", "writable", "seekable"} {
		ioDef("BytesIO", name, func(r *Runtime, args []Value) (Value, error) {
			_, _, err := r.bytesIOState(args[0], name)
			return Bool(true), err
		})
	}
	ioDef("BytesIO", "isatty", func(r *Runtime, args []Value) (Value, error) {
		_, _, err := r.bytesIOState(args[0], "isatty")
		return Bool(false), err
	})
	ioDef("BytesIO", "flush", func(r *Runtime, args []Value) (Value, error) {
		_, _, err := r.bytesIOState(args[0], "flush")
		return None, err
	})
	ioDef("BytesIO", "close", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.ioState(args[0], ioBytes, "close")
		if err != nil {
			return Value{}, err
		}
		if err := r.resizeCheck(r.ioField(st, bioBuf)); err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, bioClosed, 1)
		return None, nil
	})
	ioProp("BytesIO", "closed", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioBytes, "closed")
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, bioClosed) != 0), nil
	})
	ioDef("BytesIO", "__next__", func(r *Runtime, args []Value) (Value, error) {
		st, buf, err := r.bytesIOState(args[0], "__next__")
		if err != nil {
			return Value{}, err
		}
		line := r.bytesIOLine(st, buf, -1)
		if len(line) == 0 {
			return Value{}, raise("StopIteration", "")
		}
		return r.newBytes(string(line))
	})
	ioDef("BytesIO", "__getstate__", func(r *Runtime, args []Value) (Value, error) {
		st, buf, err := r.bytesIOState(args[0], "__getstate__")
		if err != nil {
			return Value{}, err
		}
		v, err := r.newBytes(string(r.baSlice(buf, 0, r.baLen(buf))))
		if err != nil {
			return Value{}, err
		}
		d, err := r.instanceStateDict(args[0])
		if err != nil {
			return Value{}, err
		}
		if d.Kind != model.KNone {
			if d, err = r.callMethod(d, "copy"); err != nil {
				return Value{}, err
			}
		}
		return r.newTuple([]Value{v, Int(int64(r.ioInt(st, bioPos))), d})
	})
	ioDef("BytesIO", "__setstate__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__setstate__", args, 2, 2); err != nil {
			return Value{}, err
		}
		st, err := r.ioState(args[0], ioBytes, "__setstate__")
		if err != nil {
			return Value{}, err
		}
		state := args[1]
		if state.Kind != model.KTuple || r.tupleLen(mem.Ref(state.Payload)) < 3 {
			return Value{}, raise("TypeError", "%s.__setstate__ argument should be 3-tuple, got %s", r.typeName(args[0]), r.typeName(state))
		}
		data, err := r.ioBuffer(r.tupleAt(mem.Ref(state.Payload), 0), "")
		if err != nil {
			return Value{}, err
		}
		buf := mem.Ref(r.ioField(st, bioBuf).Payload)
		if err := r.baTruncate(buf, 0); err != nil {
			return Value{}, err
		}
		if err := r.baWriteAt(buf, 0, data); err != nil {
			return Value{}, err
		}
		pv := r.tupleAt(mem.Ref(state.Payload), 1)
		if !isIntLike(pv) {
			return Value{}, raise("TypeError", "second item of state must be an integer, not %s", r.typeName(pv))
		}
		pos, _ := r.int64Of(pv)
		if pos < 0 {
			return Value{}, raise("ValueError", "position value cannot be negative")
		}
		r.ioSetInt(st, bioPos, int(pos))
		if d := r.tupleAt(mem.Ref(state.Payload), 2); d.Kind != model.KNone {
			if r.unwrap(d).Kind != model.KDict {
				return Value{}, raise("TypeError", "third item of state should be a dict, got a %s", r.typeName(d))
			}
			own, err := r.instDictValue(args[0])
			if err != nil {
				return Value{}, err
			}
			if _, err := r.callMethod(own, "update", d); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	})
	ioDef("BytesIO", "__sizeof__", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.ioState(args[0], ioBytes, "__sizeof__")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(r.sizeOf(args[0]) + r.baAlloc(mem.Ref(r.ioField(st, bioBuf).Payload)))), nil
	})
}

// bytesIOLine reads the line at the position, through its newline, at most limit bytes when
// limit >= 0.
func (r *Runtime) bytesIOLine(st, buf mem.Ref, limit int) []byte {
	pos, size := r.ioInt(st, bioPos), r.baLen(buf)
	if pos >= size {
		return nil
	}
	rest := r.baSlice(buf, pos, size)
	n := len(rest)
	if i := bytes.IndexByte(rest, '\n'); i >= 0 {
		n = i + 1
	}
	if limit >= 0 && limit < n {
		n = limit
	}
	r.ioSetInt(st, bioPos, pos+n)
	return rest[:n]
}

func init() { lazyInits = append(lazyInits, lazyInit28) }
