package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The native _io module (docs/56 §7.63): Modules/_io ported to Go. io itself is CPython's io.py
// over it. Each object of a concrete class (FileIO, BytesIO, StringIO, the Buffered classes,
// TextIOWrapper, IncrementalNewlineDecoder) keeps its state in a RecIO record its __new__ makes,
// held by a private entry: its kind, then the kind's fields, all in the arena. _IOBase keeps its
// closed flag where C keeps it, in the instance's __IOBase_closed attribute, so a Python subclass
// works without any native state.

// The kinds of _io object, the RecIO record's field 1.
const (
	ioBytes = iota + 1
	ioString
	ioFile
	ioBufReader
	ioBufWriter
	ioBufRandom
	ioBufRWPair
	ioText
	ioNLDecoder
	ioStringIter // the native iterators (stringmod.go), which share the record
	ioWeakProxy  // weakref's proxies (weakproxy.go): field 0 is the reference
	ioCSVDialect // _csv's Dialect, reader and writer (csvmod.go)
	ioCSVReader
	ioCSVWriter
	ioContext // _contextvars (ctxvars.go)
	ioContextVar
	ioToken
	ioStruct // _struct (structmod.go)
	ioStructIter
	ioHash  // the hash modules (hashmods.go)
	ioZComp // zlib's Compress, Decompress and _ZlibDecompressor (zlibmod.go)
	ioZDecomp
	ioZDecompressor
	ioDeque // _collections (collectionsmod.go)
	ioDequeIter
	ioTupleGetter
	ioArray // array (arraymod.go)
	ioArrayIter
	ioTokenizerIter // _tokenize (tokenizemod.go)
	ioPoll          // select (selectmod_unix.go)
	ioEpoll
	ioKqueue
	ioKevent
	ioSocket  // _socket (socketmod_unix.go)
	ioTypeVar // _typing (typingmod.go), these six in this order
	ioParamSpec
	ioParamSpecArgs
	ioParamSpecKwargs
	ioTypeVarTuple
	ioTypeAlias
	ioCapsule     // PyCapsule (capsule.go)
	ioXMLParser   // pyexpat's xmlparser (pyexpatmod.go)
	ioJSONScanner // _json's Scanner and Encoder (jsonmod.go)
	ioJSONEncoder
	ioHKEY           // winreg's PyHKEY (winregmod.go)
	ioWinOverlapped  // _winapi's Overlapped (winapimod.go)
	ioIOCPOverlapped // _overlapped's Overlapped (overlappedmod.go)
	ioStdPrinter     // stderrprinter (stdprinter.go)
)

const pkIOState = "\x00PyIOState"

// ioMembers are the native classes' methods, by class name, in the order their dicts list them.
var ioMembers = map[string][]member{}

func ioDef(cls, name string, fn func(r *Runtime, args []Value) (Value, error)) {
	ioMembers[cls] = append(ioMembers[cls], member{name, methodFn(name, fn)})
}

func ioKw(cls, name string, fn func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error)) {
	ioMembers[cls] = append(ioMembers[cls], member{name, methodKw(name, fn)})
}

// ioNewDef registers a native class's __new__, which takes the constructor's arguments, keywords
// included, and leaves them to __init__, as the C types' tp_new do.
func ioNewDef(cls string, fn func(r *Runtime, args []Value) (Value, error)) {
	ioKw(cls, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) { return fn(r, args) })
}

// ioProp is a native class's read-only getset.
func ioProp(cls, name string, fn func(r *Runtime, self Value) (Value, error)) {
	ioAttr(cls, name, false, fn, nil)
}

// ioPropSet is a getset with a setter.
func ioPropSet(cls, name string, get func(r *Runtime, self Value) (Value, error), set func(r *Runtime, self, v Value) error) {
	ioAttr(cls, name, false, get, set)
}

// finalizingMember is the _finalizing member of a buffered class or TextIOWrapper (a T_BOOL field
// of the C object), kept in a private entry of the instance.
func finalizingMember(cls string) {
	ioMemberSet(cls, "_finalizing", func(r *Runtime, self Value) (Value, error) {
		if cell, off, ok := r.privateEntry(mem.Ref(self.Payload), pkFinalizing); ok {
			return r.heap.EntryRaw(cell, off), nil
		}
		return Bool(false), nil
	}, func(r *Runtime, self, v Value) error {
		if v.Kind != model.KBool {
			return raise("TypeError", "attribute value type must be bool")
		}
		return r.setFnProp(self, pkFinalizing, v)
	})
}

const pkFinalizing = "\x00PyFinalizing"

// ioMember is a read-only member (a field of the C object); ioMemberSet a writable one.
func ioMember(cls, name string, fn func(r *Runtime, self Value) (Value, error)) {
	ioAttr(cls, name, true, fn, nil)
}

func ioMemberSet(cls, name string, get func(r *Runtime, self Value) (Value, error), set func(r *Runtime, self, v Value) error) {
	ioAttr(cls, name, true, get, set)
}

// ioMemberObj is a writable T_OBJECT member: del passes set the zero Value (NULL).
func ioMemberObj(cls, name string, get func(r *Runtime, self Value) (Value, error), set func(r *Runtime, self, v Value) error) {
	ioAttr(cls, name, true, get, set)
	attrs := ioPropIDs[cls]
	nullableSetters[attrs[len(attrs)-1].set] = true
}

func ioAttr(cls, name string, member bool, get func(r *Runtime, self Value) (Value, error), set func(r *Runtime, self, v Value) error) {
	g := methodFn(name, func(r *Runtime, args []Value) (Value, error) {
		if err := arity(name, args, 1, 1); err != nil {
			return Value{}, err
		}
		return get(r, args[0])
	})
	s := -1
	if set != nil {
		s = methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 2, 2); err != nil {
				return Value{}, err
			}
			return None, set(r, args[0], args[1])
		})
	}
	ioPropIDs[cls] = append(ioPropIDs[cls], nativeAttr{name, member, g, s})
}

var ioPropIDs = map[string][]nativeAttr{}

// ioClassOrder is the order the classes are made in, each after its bases.
var ioClassOrder = []struct{ name, base string }{
	{"_IOBase", ""}, {"_RawIOBase", "_IOBase"}, {"_BufferedIOBase", "_IOBase"}, {"_TextIOBase", "_IOBase"},
	{"FileIO", "_RawIOBase"}, {"BytesIO", "_BufferedIOBase"}, {"BufferedReader", "_BufferedIOBase"},
	{"BufferedWriter", "_BufferedIOBase"}, {"BufferedRandom", "_BufferedIOBase"}, {"BufferedRWPair", "_BufferedIOBase"},
	{"StringIO", "_TextIOBase"}, {"TextIOWrapper", "_TextIOBase"}, {"IncrementalNewlineDecoder", ""},
}

// ioClass is the native class name of the _io module this run made.
func (r *Runtime) ioClass(name string) (Value, error) {
	if c, ok := r.hostClasses["_io."+name]; ok {
		return c, nil
	}
	m, err := r.importModule("_io")
	if err != nil {
		return Value{}, err
	}
	return r.getAttr(m, name)
}

// makeIOClasses makes the _io classes, in ioClassOrder.
func (r *Runtime) makeIOClasses() ([]moduleConst, error) {
	var out []moduleConst
	made := map[string]Value{}
	for _, c := range ioClassOrder {
		base := typeValue(tyObject)
		if c.base != "" {
			base = made[c.base]
		}
		cls, err := r.goClass("_io", c.name, base, ioMembers[c.name])
		if err != nil {
			return nil, err
		}
		if err := r.addNativeAttrs(cls, ioPropIDs[c.name]); err != nil {
			return nil, err
		}
		r.hold(cls)
		made[c.name] = cls
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(cls)
		r.hostClasses["_io."+c.name] = cls
		out = append(out, moduleConst{c.name, cls})
	}
	bases, err := r.newTuple([]Value{typeValue(typeIDs["OSError"]), typeValue(typeIDs["ValueError"])})
	if err != nil {
		return nil, err
	}
	unsupported, err := r.goClassBases("io", "UnsupportedOperation", bases, nil)
	if err != nil {
		return nil, err
	}
	r.forever(unsupported)
	r.hostClasses["_io.UnsupportedOperation"] = unsupported
	return append(out, moduleConst{"UnsupportedOperation", unsupported}, moduleConst{"DEFAULT_BUFFER_SIZE", Int(ioDefaultBufferSize)},
		moduleConst{"BlockingIOError", typeValue(typeIDs["BlockingIOError"])}), nil
}

const ioDefaultBufferSize = 8192

// ioNew makes an instance of cls carrying a fresh state record of kind with fields fields, as the
// concrete classes' tp_new do.
func (r *Runtime) ioNew(cls Value, kind int, fields ...Value) (Value, error) {
	if !isClass(cls) {
		return Value{}, raise("TypeError", "__new__(X): X is not a type object (%s)", r.typeName(cls))
	}
	inst, err := r.newInstance(cls, None)
	if err != nil {
		return Value{}, err
	}
	r.hold(inst)
	st, err := r.newRecord(model.RecIO, append([]Value{rawInt(int64(kind))}, fields...)...)
	if err != nil {
		return Value{}, err
	}
	k, err := r.internKey(pkIOState)
	if err != nil {
		return Value{}, err
	}
	return inst, r.heap.AppendProp(uint32(inst.Payload), k, Value{Kind: model.KTuple, Payload: uint64(st)}, value.PropPrivate|value.PropWritable)
}

// ioState is self's state record when it is of kind, else the TypeError a C method raises for a
// self of another type.
func (r *Runtime) ioState(self Value, kind int, method string) (mem.Ref, error) {
	if self.Kind == model.KObj {
		if cell, off, ok := r.privateEntry(mem.Ref(self.Payload), pkIOState); ok {
			st := mem.Ref(r.heap.EntryRaw(cell, off).Pair()[1])
			if k := int(r.intField(st, 0)); k == kind || kind == ioBufRandom && (k == ioBufReader || k == ioBufWriter) {
				return st, nil
			}
		}
	}
	return 0, raise("TypeError", "descriptor '%s' requires an _io object of the right kind but received a '%s'", method, r.typeName(self))
}

// ioKind is self's state record and kind, false for an object with none (a Python subclass of
// _IOBase).
func (r *Runtime) ioKind(self Value) (mem.Ref, int, bool) {
	if self.Kind != model.KObj {
		return 0, 0, false
	}
	cell, off, ok := r.privateEntry(mem.Ref(self.Payload), pkIOState)
	if !ok {
		return 0, 0, false
	}
	st := mem.Ref(r.heap.EntryRaw(cell, off).Pair()[1])
	return st, int(r.intField(st, 0)), true
}

// ioField and ioSetField are state record field i (after the kind).
func (r *Runtime) ioField(st mem.Ref, i int) Value { return r.field(st, 1+i) }

func (r *Runtime) ioSetField(st mem.Ref, i int, v Value) { r.setField(st, 1+i, v) }

func (r *Runtime) ioInt(st mem.Ref, i int) int { return int(r.intField(st, 1+i)) }

func (r *Runtime) ioSetInt(st mem.Ref, i int, n int) { r.setIntField(st, 1+i, int64(n)) }

func (r *Runtime) unsupported(msg string) error {
	cls, err := r.ioClass("UnsupportedOperation")
	if err != nil {
		return err
	}
	s, err := r.newStr(msg)
	if err != nil {
		return err
	}
	exc, err := r.call(cls, []Value{s})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

// iobaseClosed reads self.closed, as the C helpers do through the attribute.
func (r *Runtime) iobaseClosed(self Value) (bool, error) {
	v, err := r.getAttr(self, "closed")
	if err != nil {
		return false, err
	}
	return r.truth(v)
}

func (r *Runtime) checkClosedAttr(self Value) error {
	closed, err := r.iobaseClosed(self)
	if err != nil {
		return err
	}
	if closed {
		return raise("ValueError", "I/O operation on closed file.")
	}
	return nil
}

// checkBool calls self.<name>() and raises UnsupportedOperation(msg) when it is false.
func (r *Runtime) checkBool(self Value, name, msg string) error {
	v, err := r.callMethod(self, name)
	if err != nil {
		return err
	}
	if v != Bool(true) {
		return r.unsupported(msg)
	}
	return nil
}

// sizeArg reads read()'s size: None or an index, -1 meaning all.
func (r *Runtime) sizeArg(args []Value, i int) (int, error) {
	if len(args) <= i || args[i].Kind == model.KNone {
		return -1, nil
	}
	v, err := r.indexValue(args[i])
	if err != nil {
		return 0, err
	}
	n, ok := r.int64Of(v)
	if !ok {
		return 0, raise("OverflowError", "Python int too large to convert to C ssize_t")
	}
	return int(n), nil
}

// ioBuffer is a bytes-like argument's content, as the buffer protocol gives it.
func (r *Runtime) ioBuffer(v Value, fn string) ([]byte, error) {
	u, err := r.bufferOf(v)
	if err != nil {
		return nil, err
	}
	switch u = r.unwrap(u); u.Kind {
	case model.KBytes, model.KByteArray:
		return []byte(r.bytesOf(u)), nil
	case model.KMemView:
		return r.mvToBytes(u)
	}
	if fn == "" {
		return nil, raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(v))
	}
	return nil, raise("TypeError", "%s() argument must be a bytes-like object, not %s", fn, r.typeName(v))
}

// writeInto copies data into a writable buffer b (readinto's argument) and returns how much fit.
func (r *Runtime) writeInto(b Value, data []byte) (int, error) {
	u, err := r.bufferOf(b)
	if err != nil {
		return 0, err
	}
	u = r.unwrap(u)
	switch u.Kind {
	case model.KByteArray:
		n := min(len(data), r.baLen(mem.Ref(u.Payload)))
		return n, r.baWriteAt(mem.Ref(u.Payload), 0, data[:n])
	case model.KMemView:
		n, err := r.length(u)
		if err != nil {
			return 0, err
		}
		n = min(n, len(data))
		if n == 0 {
			return 0, nil
		}
		src, err := r.newBytes(string(data[:n]))
		if err != nil {
			return 0, err
		}
		sl, err := r.call(typeValue(tySlice), []Value{Int(0), Int(int64(n))})
		if err != nil {
			return 0, err
		}
		return n, r.setItem(u, sl, src)
	}
	return 0, raise("TypeError", "readinto() argument must be read-write bytes-like object, not %s", r.typeName(b))
}

func lazyInit29() {
	// _IOBase
	ioDef("_IOBase", "seek", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, r.unsupported("seek")
	})
	ioDef("_IOBase", "tell", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("tell", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.callMethod(args[0], "seek", Int(0), Int(1))
	})
	ioDef("_IOBase", "truncate", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, r.unsupported("truncate")
	})
	ioDef("_IOBase", "flush", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("flush", args, 1, 1); err != nil {
			return Value{}, err
		}
		return None, r.checkClosedAttr(args[0])
	})
	ioDef("_IOBase", "close", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("close", args, 1, 1); err != nil {
			return Value{}, err
		}
		self := args[0]
		if closed, err := r.iobaseIsClosed(self); err != nil || closed {
			return None, err
		}
		_, ferr := r.callMethod(self, "flush")
		// The flag's store runs the instance's __setattr__, where flush's exception, which nothing
		// counts until a handler binds it, must stay alive.
		pe := r.fly(ferr)
		err := r.setAttr(self, "__IOBase_closed", Bool(true))
		r.landed(pe)
		if err != nil {
			return Value{}, err
		}
		return None, ferr
	})
	ioDef("_IOBase", "seekable", func(r *Runtime, args []Value) (Value, error) { return Bool(false), nil })
	ioDef("_IOBase", "readable", func(r *Runtime, args []Value) (Value, error) { return Bool(false), nil })
	ioDef("_IOBase", "writable", func(r *Runtime, args []Value) (Value, error) { return Bool(false), nil })
	ioDef("_IOBase", "_checkClosed", func(r *Runtime, args []Value) (Value, error) {
		return None, r.checkClosedAttr(args[0])
	})
	ioDef("_IOBase", "_checkSeekable", func(r *Runtime, args []Value) (Value, error) {
		return Bool(true), r.checkBool(args[0], "seekable", "File or stream is not seekable.")
	})
	ioDef("_IOBase", "_checkReadable", func(r *Runtime, args []Value) (Value, error) {
		return Bool(true), r.checkBool(args[0], "readable", "File or stream is not readable.")
	})
	ioDef("_IOBase", "_checkWritable", func(r *Runtime, args []Value) (Value, error) {
		return Bool(true), r.checkBool(args[0], "writable", "File or stream is not writable.")
	})
	ioDef("_IOBase", "__enter__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__enter__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return args[0], r.checkClosedAttr(args[0])
	})
	ioDef("_IOBase", "__exit__", func(r *Runtime, args []Value) (Value, error) {
		return r.callMethod(args[0], "close")
	})
	ioDef("_IOBase", "fileno", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, r.unsupported("fileno")
	})
	ioDef("_IOBase", "isatty", func(r *Runtime, args []Value) (Value, error) {
		return Bool(false), r.checkClosedAttr(args[0])
	})
	ioDef("_IOBase", "readline", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readline", args, 1, 2); err != nil {
			return Value{}, err
		}
		limit, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		return r.iobaseReadline(args[0], limit)
	})
	ioDef("_IOBase", "__iter__", func(r *Runtime, args []Value) (Value, error) {
		return args[0], r.checkClosedAttr(args[0])
	})
	ioDef("_IOBase", "__next__", func(r *Runtime, args []Value) (Value, error) {
		line, err := r.callMethod(args[0], "readline")
		if err != nil {
			return Value{}, err
		}
		n, err := r.length(line)
		if err != nil {
			return Value{}, err
		}
		if n == 0 {
			return Value{}, raise("StopIteration", "")
		}
		return line, nil
	})
	ioDef("_IOBase", "readlines", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readlines", args, 1, 2); err != nil {
			return Value{}, err
		}
		hint, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		return r.iobaseReadlines(args[0], hint)
	})
	ioDef("_IOBase", "writelines", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("writelines", args, 2, 2); err != nil {
			return Value{}, err
		}
		if err := r.checkClosedAttr(args[0]); err != nil {
			return Value{}, err
		}
		it, err := r.getIter(args[1])
		if err != nil {
			return Value{}, err
		}
		for {
			line, ok, err := r.next(it)
			if err != nil {
				return Value{}, err
			}
			if !ok {
				return None, nil
			}
			if _, err := r.callMethod(args[0], "write", line); err != nil {
				return Value{}, err
			}
		}
	})
	ioDef("_IOBase", "__del__", func(r *Runtime, args []Value) (Value, error) {
		return None, r.iobaseFinalize(args[0])
	})
	ioProp("_IOBase", "__dict__", func(r *Runtime, self Value) (Value, error) { return r.instDictValue(self) })
	ioProp("_IOBase", "closed", func(r *Runtime, self Value) (Value, error) {
		closed, err := r.iobaseIsClosed(self)
		return Bool(closed), err
	})

	// _RawIOBase
	ioDef("_RawIOBase", "read", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("read", args, 1, 2); err != nil {
			return Value{}, err
		}
		n, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		if n < 0 {
			return r.callMethod(args[0], "readall")
		}
		b, err := r.newByteArrayN(n)
		if err != nil {
			return Value{}, err
		}
		r.hold(b)
		got, err := r.callMethod(args[0], "readinto", b)
		if err != nil || got.Kind == model.KNone {
			return got, err
		}
		k, err := r.indexValue(got)
		if err != nil {
			return Value{}, err
		}
		m, fits := r.int64Of(k)
		ba := mem.Ref(b.Payload)
		switch {
		case !fits:
			return Value{}, raise("ValueError", "cannot fit 'int' into an index-sized integer")
		case m < 0:
			return Value{}, raise("SystemError", "Negative size passed to PyBytes_FromStringAndSize")
		case m > int64(r.baLen(ba)):
			// CPython reads past the buffer here.
			return Value{}, raise("ValueError", "readinto returned %d outside buffer size %d", m, r.baLen(ba))
		}
		return r.newBytesPrefix(ba, int(m))
	})
	ioDef("_RawIOBase", "readall", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readall", args, 1, 1); err != nil {
			return Value{}, err
		}
		var out []byte
		for {
			chunk, err := r.callMethod(args[0], "read", Int(ioDefaultBufferSize))
			if err != nil {
				return Value{}, err
			}
			if chunk.Kind == model.KNone {
				if out == nil {
					return None, nil
				}
				break
			}
			if chunk.Kind != model.KBytes {
				return Value{}, raise("TypeError", "read() should return bytes")
			}
			s := r.bytesOf(chunk)
			if s == "" {
				break
			}
			out = append(out, s...)
		}
		return r.newBytes(string(out))
	})
	ioDef("_RawIOBase", "readinto", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("NotImplementedError", "")
	})
	ioDef("_RawIOBase", "write", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("NotImplementedError", "")
	})

	// _BufferedIOBase
	for _, name := range []string{"detach", "read", "read1", "write"} {
		ioDef("_BufferedIOBase", name, func(r *Runtime, args []Value) (Value, error) {
			return Value{}, r.unsupported(name)
		})
	}
	for _, name := range []string{"readinto", "readinto1"} {
		method := map[string]string{"readinto": "read", "readinto1": "read1"}[name]
		ioDef("_BufferedIOBase", name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args, 2, 2); err != nil {
				return Value{}, err
			}
			n, err := r.length(args[1])
			if err != nil {
				return Value{}, err
			}
			data, err := r.callMethod(args[0], method, Int(int64(n)))
			if err != nil {
				return Value{}, err
			}
			if data.Kind != model.KBytes {
				return Value{}, raise("TypeError", "%s() should return bytes", method)
			}
			k, err := r.writeInto(args[1], []byte(r.bytesOf(data)))
			return Int(int64(k)), err
		})
	}

	// _TextIOBase
	for _, name := range []string{"detach", "read", "readline", "write"} {
		ioDef("_TextIOBase", name, func(r *Runtime, args []Value) (Value, error) {
			return Value{}, r.unsupported(name)
		})
	}
	for _, name := range []string{"encoding", "newlines", "errors"} {
		ioProp("_TextIOBase", name, func(r *Runtime, self Value) (Value, error) { return None, nil })
	}

	spec("_io").consts = func(r *Runtime) ([]moduleConst, error) { return r.makeIOClasses() }
}

// iobaseIsClosed is whether close() has run: the __IOBase_closed attribute, as C reads it.
func (r *Runtime) iobaseIsClosed(self Value) (bool, error) {
	v, ok, err := r.lookupAttr(self, "__IOBase_closed")
	if err != nil || !ok {
		return false, err
	}
	return r.truth(v)
}

// iobaseFinalize is _IOBase's finalizer: close() unless already closed, what it raises reported as
// unraisable, as iobase_finalize does.
// iobaseFinalize is iobase_finalize: close() an object that says it is open. One whose closed
// cannot be read is unusable and left alone; close()'s failure is reported only in dev mode.
func (r *Runtime) iobaseFinalize(self Value) error {
	closed, err := r.iobaseClosed(self)
	if err != nil || closed {
		return nil
	}
	r.setAttr(self, "_finalizing", Bool(true))
	if _, err := r.callMethod(self, "close"); err != nil && r.opts.Config.Flags.DevMode != 0 {
		r.unraisable(self, err)
	}
	return nil
}

// iobaseReadline is _IOBase.readline: peek() when the object has it, else read(1) at a time.
func (r *Runtime) iobaseReadline(self Value, limit int) (Value, error) {
	peek, perr := r.getAttr(self, "peek")
	hasPeek := perr == nil
	var out []byte
	for limit < 0 || len(out) < limit {
		n := 1
		if hasPeek {
			ahead, err := r.call(peek, []Value{Int(1)})
			if err != nil {
				return Value{}, err
			}
			if ahead.Kind != model.KBytes {
				return Value{}, raise("OSError", "peek() should have returned a bytes object, not '%s'", r.typeName(ahead))
			}
			s := r.bytesOf(ahead)
			if s != "" {
				n = len(s)
				for i := 0; i < len(s); i++ {
					if s[i] == '\n' {
						n = i + 1
						break
					}
				}
				if limit >= 0 {
					n = min(n, limit-len(out))
				}
			}
		}
		b, err := r.callMethod(self, "read", Int(int64(n)))
		if err != nil {
			return Value{}, err
		}
		if b.Kind != model.KBytes {
			return Value{}, raise("OSError", "read() should have returned a bytes object, not '%s'", r.typeName(b))
		}
		s := r.bytesOf(b)
		if s == "" {
			break
		}
		out = append(out, s...)
		if out[len(out)-1] == '\n' {
			break
		}
	}
	return r.newBytes(string(out))
}

// iobaseReadlines is readlines(hint): lines until their total length reaches hint.
func (r *Runtime) iobaseReadlines(self Value, hint int) (Value, error) {
	var lines []Value
	total := 0
	it, err := r.getIter(self)
	if err != nil {
		return Value{}, err
	}
	for {
		line, ok, err := r.next(it)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			break
		}
		r.hold(line)
		lines = append(lines, line)
		if hint > 0 {
			n, err := r.length(line)
			if err != nil {
				return Value{}, err
			}
			if total += n; total >= hint {
				break
			}
		}
	}
	return r.newList(lines)
}

func init() { lazyInits = append(lazyInits, lazyInit29) }
