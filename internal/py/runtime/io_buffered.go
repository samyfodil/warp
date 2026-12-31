package runtime

import (
	"bytes"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _io.BufferedReader, BufferedWriter, BufferedRandom and BufferedRWPair, as Modules/_io/bufferedio.c:
// a read buffer and a write buffer over a raw stream, whose methods they call (a native FileIO or a
// Python RawIOBase alike).

// The Buffered classes' state fields.
const (
	bfRaw      = iota // the raw stream, None once detached
	bfSize            // the buffer size
	bfRead            // the read buffer: bytes
	bfReadPos         // where reading resumes in it
	bfWrite           // the write buffer: a bytearray
	bfOK              // 1 once __init__ ran
	bfDetached        // 1 after detach()
	bfReader          // BufferedRWPair's BufferedReader
	bfWriter          // BufferedRWPair's BufferedWriter
	bfLock            // the buffer lock, an RLock record
)

var bufferedClasses = []string{"BufferedReader", "BufferedWriter", "BufferedRandom"}

// bufState is a Buffered object's state, checked initialized and attached.
func (r *Runtime) bufState(self Value, method string) (mem.Ref, int, error) {
	st, kind, ok := r.ioKind(self)
	if !ok || kind < ioBufReader || kind > ioBufRandom {
		return 0, 0, raise("TypeError", "descriptor '%s' requires a buffered object but received a '%s'", method, r.typeName(self))
	}
	if r.ioInt(st, bfOK) == 0 {
		if r.ioInt(st, bfDetached) != 0 {
			return 0, 0, raise("ValueError", "raw stream has been detached")
		}
		return 0, 0, raise("ValueError", "I/O operation on uninitialized object")
	}
	return st, kind, nil
}

func (r *Runtime) bufRaw(st mem.Ref) Value { return r.ioField(st, bfRaw) }

// bufEnter is ENTER_BUFFERED: it takes self's buffer lock, which the caller releases with
// lockRelease. The thread that holds it gets RuntimeError, any other waits, running no signal
// handler meanwhile. A wait at shutdown gives up after a second, as the holder may never run again.
func (r *Runtime) bufEnter(self Value, st mem.Ref) (Value, error) {
	l := r.ioField(st, bfLock)
	if r.intField(mem.Ref(l.Payload), 0) == r.cur.ident {
		s, err := r.toRepr(self)
		if err != nil {
			return Value{}, err
		}
		return Value{}, raise("RuntimeError", "reentrant call inside %s", s)
	}
	timeout := -1.0
	if r.finalizing {
		timeout = 1
	}
	t := r.cur
	t.holdSignals = true
	ok, err := r.lockAcquire(l, true, timeout)
	t.holdSignals = false
	if err == nil && !ok {
		var s string
		if s, err = r.toRepr(self); err == nil {
			err = raise("RuntimeError", "could not acquire lock for %s at interpreter shutdown, possibly due to daemon threads", s)
		}
	}
	return l, err
}

// bufReadAvail is the read buffer's unread bytes.
func (r *Runtime) bufReadAvail(st mem.Ref) []byte {
	buf := r.ioField(st, bfRead)
	if buf.Kind != model.KBytes {
		return nil
	}
	s := r.bytesOf(buf)
	pos := r.ioInt(st, bfReadPos)
	if pos >= len(s) {
		return nil
	}
	return []byte(s[pos:])
}

// bufUnread views the read buffer's unread bytes in the arena, valid until the next allocation.
func (r *Runtime) bufUnread(st mem.Ref) string {
	buf := r.ioField(st, bfRead)
	if buf.Kind != model.KBytes {
		return ""
	}
	s := r.m.ViewString(mem.Ref(buf.Payload))
	return s[min(r.ioInt(st, bfReadPos), len(s)):]
}

// bufSetRead replaces the read buffer.
func (r *Runtime) bufSetRead(st mem.Ref, b []byte) error {
	v, err := r.newBytes(string(b))
	if err != nil {
		return err
	}
	r.ioSetField(st, bfRead, v)
	r.ioSetInt(st, bfReadPos, 0)
	return nil
}

// bufClosed is raw.closed.
func (r *Runtime) bufClosed(st mem.Ref) (bool, error) {
	v, err := r.getAttr(r.bufRaw(st), "closed")
	if err != nil {
		return false, err
	}
	return r.truth(v)
}

// checkBufClosed raises msg when the raw stream is closed and nothing is buffered to read, as
// CHECK_CLOSED does.
func (r *Runtime) checkBufClosed(st mem.Ref, msg string) error {
	closed, err := r.bufClosed(st)
	if err != nil {
		return err
	}
	if closed && len(r.bufReadAvail(st)) == 0 {
		return raise("ValueError", "%s", msg)
	}
	return nil
}

// rawRead is raw.read(n): bytes, or nil for None (would block).
func (r *Runtime) rawRead(st mem.Ref, n int) ([]byte, bool, error) {
	v, err := r.callMethod(r.bufRaw(st), "read", Int(int64(n)))
	if err != nil {
		return nil, false, err
	}
	if v.Kind == model.KNone {
		return nil, false, nil
	}
	if v.Kind != model.KBytes {
		return nil, false, raise("TypeError", "read() should return bytes")
	}
	s := r.bytesOf(v)
	if len(s) > n {
		return nil, false, raise("OSError", "raw read() returned invalid length %d (should have been between 0 and %d)", len(s), n)
	}
	return []byte(s), true, nil
}

// bufRawWrite is _bufferedwriter_raw_write: raw.write(b), how much it took, and whether it would
// have blocked (it returned None).
func (r *Runtime) bufRawWrite(st mem.Ref, b []byte) (int, bool, error) {
	raw := r.bufRaw(st)
	m, err := r.getAttr(raw, "write")
	if err != nil {
		return 0, false, err
	}
	var res Value
	if m.Kind == model.KMeth && r.methFunc(m) == fileIOWrite && r.methSelf(m) == raw {
		// FileIO's own write takes b as it is, as CPython's takes a memoryview of it: no copy of all
		// that is left to write for each write.
		var fst mem.Ref
		if fst, err = r.fileIOState(raw, "write", true); err == nil {
			if err = r.checkFioWritable(fst); err == nil {
				res, err = r.fioWrite(fst, b)
			}
		}
	} else {
		var chunk Value
		if chunk, err = r.newBytes(string(b)); err != nil {
			return 0, false, err
		}
		res, err = r.call(m, []Value{chunk})
	}
	if err != nil {
		if r.errIs(err, "BlockingIOError") {
			return 0, false, raise("RuntimeError", "self.raw should implement RawIOBase: it should not raise BlockingIOError")
		}
		return 0, false, err
	}
	if res.Kind == model.KNone {
		return 0, true, nil
	}
	k, err := r.indexValue(res)
	if err != nil {
		return 0, false, err
	}
	w, _ := r.int64Of(k)
	if w < 0 || int(w) > len(b) {
		return 0, false, raise("OSError", "raw write() returned invalid length %d (should have been between 0 and %d)", w, len(b))
	}
	return int(w), false, nil
}

// bufFlush writes the write buffer out, as _bufferedwriter_flush_unlocked; a failed write keeps the
// buffer.
func (r *Runtime) bufFlush(st mem.Ref) error {
	wb := r.ioField(st, bfWrite)
	if wb.Kind != model.KByteArray {
		return nil
	}
	ref := mem.Ref(wb.Payload)
	for r.baLen(ref) > 0 {
		n := r.baLen(ref)
		w, blocked, err := r.bufRawWrite(st, r.baSlice(ref, 0, n))
		if err != nil {
			return err
		}
		if blocked {
			return r.blockingError(0)
		}
		rest := r.baSlice(ref, w, n)
		if err := r.baTruncate(ref, 0); err != nil {
			return err
		}
		if err := r.baWriteAt(ref, 0, rest); err != nil {
			return err
		}
		// A write a signal cut short is partial: its handler runs before the next one blocks.
		if err := r.sigDispatch(); err != nil {
			return err
		}
	}
	return nil
}

// bufWrite is bufferedwriter_write: data that fits joins the buffer; else the buffer is written out
// first (a failure keeps it), then data straight to the raw stream while more than a buffer of it
// remains (a failure loses it), then the rest is buffered. A non-blocking raw stream that would
// block raises BlockingIOError with what was taken.
func (r *Runtime) bufWrite(st mem.Ref, data []byte) (Value, error) {
	wb := mem.Ref(r.ioField(st, bfWrite).Payload)
	size := r.ioInt(st, bfSize)
	if len(data) <= size-r.baLen(wb) {
		return Int(int64(len(data))), r.baWriteAt(wb, r.baLen(wb), data)
	}
	if err := r.bufFlush(st); err != nil {
		if !r.errIs(err, "BlockingIOError") {
			return Value{}, err
		}
		// The buffer is full: take what fits, and say so.
		avail := size - r.baLen(wb)
		if len(data) <= avail {
			return Int(int64(len(data))), r.baWriteAt(wb, r.baLen(wb), data)
		}
		if err := r.baWriteAt(wb, r.baLen(wb), data[:avail]); err != nil {
			return Value{}, err
		}
		return Value{}, r.blockingError(avail)
	}
	written := 0
	for len(data)-written > size {
		n, blocked, err := r.bufRawWrite(st, data[written:])
		if err != nil {
			return Value{}, err
		}
		if blocked {
			// Buffer as much as fits, and raise with all that was taken.
			k := min(len(data)-written, size)
			if err := r.baWriteAt(wb, 0, data[written:written+k]); err != nil {
				return Value{}, err
			}
			return Value{}, r.blockingError(written + k)
		}
		written += n
		if err := r.sigDispatch(); err != nil {
			return Value{}, err
		}
	}
	if err := r.baTruncate(wb, 0); err != nil {
		return Value{}, err
	}
	return Int(int64(len(data))), r.baWriteAt(wb, 0, data[written:])
}

// blockingError is BlockingIOError(EAGAIN, "write could not complete without blocking", written).
func (r *Runtime) blockingError(written int) error {
	msg, err := r.newStr("write could not complete without blocking")
	if err != nil {
		return err
	}
	exc, err := r.call(typeValue(typeIDs["BlockingIOError"]), []Value{Int(int64(syscall.EAGAIN)), msg, Int(int64(written))})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

// bufRawTell is raw.tell(), which must be non-negative.
func (r *Runtime) bufRawTell(st mem.Ref) (int64, error) {
	v, err := r.callMethod(r.bufRaw(st), "tell")
	if err != nil {
		return 0, err
	}
	k, err := r.indexValue(v)
	if err != nil {
		return 0, err
	}
	n, _ := r.int64Of(k)
	if n < 0 {
		return 0, raise("OSError", "Raw stream returned invalid position %d", n)
	}
	return n, nil
}

// bufReadN is read(n): -1 for everything, the buffered bytes first.
func (r *Runtime) bufReadN(st mem.Ref, n int) (Value, error) {
	avail := r.bufReadAvail(st)
	if n < 0 {
		if err := r.bufSetRead(st, nil); err != nil {
			return Value{}, err
		}
		raw := r.bufRaw(st)
		if _, err := r.getAttr(raw, "readall"); err == nil {
			chunk, err := r.callMethod(raw, "readall")
			if err != nil {
				return Value{}, err
			}
			if chunk.Kind == model.KNone {
				if len(avail) == 0 {
					return None, nil
				}
				return r.newBytes(string(avail))
			}
			if chunk.Kind != model.KBytes {
				return Value{}, raise("TypeError", "readall() should return bytes")
			}
			return r.newBytes(string(avail) + r.bytesOf(chunk))
		}
		out := avail
		for {
			chunk, ok, err := r.rawRead(st, ioDefaultBufferSize)
			if err != nil {
				return Value{}, err
			}
			if !ok {
				if len(out) == 0 {
					return None, nil
				}
				break
			}
			if len(chunk) == 0 {
				break
			}
			out = append(out, chunk...)
		}
		return r.newBytes(string(out))
	}
	if n <= len(avail) {
		r.ioSetInt(st, bfReadPos, r.ioInt(st, bfReadPos)+n)
		return r.newBytes(string(avail[:n]))
	}
	// Consumed before the raw reads, during which another thread's buffered read takes no lock.
	r.ioSetInt(st, bfReadPos, r.ioInt(st, bfReadPos)+len(avail))
	out := avail
	wanted := max(r.ioInt(st, bfSize), n)
	blocked := false
	for len(out) < n {
		chunk, ok, err := r.rawRead(st, wanted)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			blocked = true
			break
		}
		if len(chunk) == 0 {
			break
		}
		out = append(out, chunk...)
	}
	k := min(n, len(out))
	if err := r.bufSetRead(st, out[k:]); err != nil {
		return Value{}, err
	}
	if len(out) == 0 && blocked {
		return None, nil
	}
	return r.newBytes(string(out[:k]))
}

// bufPeek returns the read buffer's unread bytes, filled by one raw read when there are none.
func (r *Runtime) bufPeek(st mem.Ref) ([]byte, error) {
	if have := r.bufReadAvail(st); len(have) > 0 {
		return have, nil
	}
	chunk, ok, err := r.rawRead(st, r.ioInt(st, bfSize))
	if err != nil || !ok || len(chunk) == 0 {
		return nil, err
	}
	return chunk, r.bufSetRead(st, chunk)
}

// bufReadline reads through the next newline, at most limit bytes when limit >= 0.
func (r *Runtime) bufReadline(st mem.Ref, limit int) (Value, error) {
	var out []byte
	for limit < 0 || len(out) < limit {
		have := r.bufReadAvail(st)
		if len(have) == 0 {
			var err error
			if have, err = r.bufPeek(st); err != nil {
				return Value{}, err
			}
			if len(have) == 0 {
				break
			}
		}
		take := len(have)
		if i := bytes.IndexByte(have, '\n'); i >= 0 {
			take = i + 1
		}
		if limit >= 0 {
			take = min(take, limit-len(out))
		}
		out = append(out, have[:take]...)
		r.ioSetInt(st, bfReadPos, r.ioInt(st, bfReadPos)+take)
		if out[len(out)-1] == '\n' {
			break
		}
	}
	return r.newBytes(string(out))
}

// bufLine is _buffered_readline: a line, or limit bytes, that the buffer already holds is taken
// without the lock.
func (r *Runtime) bufLine(self Value, st mem.Ref, kind, limit int) (Value, error) {
	have := r.bufUnread(st)
	n := len(have)
	if limit >= 0 {
		n = min(n, limit)
	}
	if n != limit && strings.IndexByte(have[:n], '\n') < 0 {
		l, err := r.bufEnter(self, st)
		if err != nil {
			return Value{}, err
		}
		defer r.lockRelease(l)
		if kind == ioBufRandom {
			if err := r.bufFlush(st); err != nil {
				return Value{}, err
			}
		}
	}
	return r.bufReadline(st, limit)
}

// bufUndoReadAhead moves the raw stream back over the unread buffered bytes before a write or a
// seek, as BufferedRandom does.
func (r *Runtime) bufUndoReadAhead(st mem.Ref) error {
	if n := len(r.bufReadAvail(st)); n > 0 {
		if _, err := r.callMethod(r.bufRaw(st), "seek", Int(int64(-n)), Int(1)); err != nil {
			return err
		}
	}
	return r.bufSetRead(st, nil)
}

func (r *Runtime) bufCanRead(kind int) bool  { return kind == ioBufReader || kind == ioBufRandom }
func (r *Runtime) bufCanWrite(kind int) bool { return kind == ioBufWriter || kind == ioBufRandom }

func lazyInit27() {
	kinds := map[string]int{"BufferedReader": ioBufReader, "BufferedWriter": ioBufWriter, "BufferedRandom": ioBufRandom}
	for _, cls := range bufferedClasses {
		kind := kinds[cls]
		ioNewDef(cls, func(r *Runtime, args []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "%s.__new__(): not enough arguments", cls)
			}
			return r.ioNew(args[0], kind, None, rawInt(ioDefaultBufferSize), None, rawInt(0), None, rawInt(0), rawInt(0), None, None, None)
		})
		ioKw(cls, "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			vals := []Value{{}, Int(ioDefaultBufferSize)}
			if len(args) > 3 {
				return Value{}, raise("TypeError", "%s() takes at most 2 arguments (%d given)", cls, len(args)-1)
			}
			copy(vals, args[1:])
			for i, k := range kwn {
				j := indexOf([]string{"raw", "buffer_size"}, k)
				if j < 0 {
					return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for %s()", k, cls)
				}
				vals[j] = kwv[i]
			}
			if vals[0].Kind == model.KUnbound {
				return Value{}, raise("TypeError", "%s() missing required argument 'raw' (pos 1)", cls)
			}
			self, raw := args[0], vals[0]
			st, _, ok := r.ioKind(self)
			if !ok {
				return Value{}, raise("TypeError", "%s.__init__ requires a %s object", cls, cls)
			}
			r.ioSetInt(st, bfOK, 0)
			r.ioSetInt(st, bfDetached, 0)
			if kind == ioBufRandom {
				if err := r.checkBool(raw, "seekable", "File or stream is not seekable."); err != nil {
					return Value{}, err
				}
			}
			if r.bufCanRead(kind) {
				if err := r.checkBool(raw, "readable", "File or stream is not readable."); err != nil {
					return Value{}, err
				}
			}
			if r.bufCanWrite(kind) {
				if err := r.checkBool(raw, "writable", "File or stream is not writable."); err != nil {
					return Value{}, err
				}
			}
			size, err := r.sizeArg(vals, 1)
			if err != nil {
				return Value{}, err
			}
			if size <= 0 {
				return Value{}, raise("ValueError", "buffer size must be strictly positive")
			}
			r.ioSetField(st, bfRaw, raw)
			r.ioSetInt(st, bfSize, size)
			if err := r.bufSetRead(st, nil); err != nil {
				return Value{}, err
			}
			wb, err := r.newByteArray("")
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, bfWrite, wb)
			lock, err := r.newLock(model.RecRLock)
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, bfLock, lock)
			r.ioSetInt(st, bfOK, 1)
			return None, nil
		})
		ioDef(cls, "detach", func(r *Runtime, args []Value) (Value, error) {
			st, _, err := r.bufState(args[0], "detach")
			if err != nil {
				return Value{}, err
			}
			if _, err := r.callMethod(args[0], "flush"); err != nil {
				return Value{}, err
			}
			raw := r.bufRaw(st)
			r.ioSetField(st, bfRaw, None)
			r.ioSetInt(st, bfOK, 0)
			r.ioSetInt(st, bfDetached, 1)
			return raw, nil
		})
		ioDef(cls, "flush", func(r *Runtime, args []Value) (Value, error) {
			st, kind, err := r.bufState(args[0], "flush")
			if err != nil {
				return Value{}, err
			}
			if closed, err := r.bufClosed(st); err != nil {
				return Value{}, err
			} else if closed {
				return Value{}, raise("ValueError", "flush of closed file")
			}
			if !r.bufCanWrite(kind) {
				return None, nil
			}
			l, err := r.bufEnter(args[0], st)
			if err != nil {
				return Value{}, err
			}
			defer r.lockRelease(l)
			if err := r.bufFlush(st); err != nil {
				return Value{}, err
			}
			if kind == ioBufRandom {
				if err := r.bufUndoReadAhead(st); err != nil {
					return Value{}, err
				}
			}
			return None, nil
		})
		ioDef(cls, "close", func(r *Runtime, args []Value) (Value, error) {
			self := args[0]
			st, _, err := r.bufState(self, "close")
			if err != nil {
				return Value{}, err
			}
			l, err := r.bufEnter(self, st)
			if err != nil {
				return Value{}, err
			}
			closed, err := r.bufClosed(st)
			if err == nil && !closed {
				if fin, err := r.getAttr(self, "_finalizing"); err == nil {
					if t, _ := r.truth(fin); t {
						if _, err := r.callMethod(r.bufRaw(st), "_dealloc_warn", self); err != nil && !r.errIs(err, "AttributeError") {
							r.unraisable(self, err)
						}
					}
				}
			}
			r.lockRelease(l)
			if err != nil || closed {
				return None, err
			}
			// flush takes the lock itself.
			_, ferr := r.callMethod(self, "flush")
			pe := r.fly(ferr)
			if l, err = r.bufEnter(self, st); err != nil {
				r.landed(pe)
				return Value{}, err
			}
			defer r.lockRelease(l)
			_, cerr := r.callMethod(r.bufRaw(st), "close")
			r.bufSetRead(st, nil)
			if ferr != nil && cerr != nil {
				r.chainContext(cerr, ferr)
			}
			r.landed(pe)
			if ferr != nil {
				if cerr != nil {
					return Value{}, cerr
				}
				return Value{}, ferr
			}
			return None, cerr
		})
		for _, name := range []string{"seekable", "readable", "writable", "fileno", "isatty"} {
			if name == "readable" && kind == ioBufWriter || name == "writable" && kind == ioBufReader {
				continue
			}
			ioDef(cls, name, func(r *Runtime, args []Value) (Value, error) {
				st, _, err := r.bufState(args[0], name)
				if err != nil {
					return Value{}, err
				}
				return r.callMethod(r.bufRaw(st), name)
			})
		}
		ioDef(cls, "_dealloc_warn", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("_dealloc_warn", args, 2, 2); err != nil {
				return Value{}, err
			}
			st, _, err := r.bufState(args[0], "_dealloc_warn")
			if err != nil {
				return None, nil
			}
			if _, err := r.callMethod(r.bufRaw(st), "_dealloc_warn", args[1]); err != nil && !r.errIs(err, "AttributeError") {
				return Value{}, err
			}
			return None, nil
		})
		ioDef(cls, "seek", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("seek", args, 2, 3); err != nil {
				return Value{}, err
			}
			st, kind, err := r.bufState(args[0], "seek")
			if err != nil {
				return Value{}, err
			}
			if args[1].Kind == model.KFloat {
				return Value{}, raise("TypeError", "an integer is required")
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
			if whence < 0 || whence > 2 {
				return Value{}, raise("ValueError", "whence value %d unsupported", whence)
			}
			if err := r.checkBufClosed(st, "seek of closed file"); err != nil {
				return Value{}, err
			}
			if err := r.checkBool(r.bufRaw(st), "seekable", "File or stream is not seekable."); err != nil {
				return Value{}, err
			}
			l, err := r.bufEnter(args[0], st)
			if err != nil {
				return Value{}, err
			}
			defer r.lockRelease(l)
			if r.bufCanWrite(kind) {
				if err := r.bufFlush(st); err != nil {
					return Value{}, err
				}
			}
			if whence == 1 {
				pos -= len(r.bufReadAvail(st))
			}
			res, err := r.callMethod(r.bufRaw(st), "seek", Int(int64(pos)), Int(int64(whence)))
			if err != nil {
				return Value{}, err
			}
			if err := r.bufSetRead(st, nil); err != nil {
				return Value{}, err
			}
			k, err := r.indexValue(res)
			if err != nil {
				return Value{}, err
			}
			if n, _ := r.int64Of(k); n < 0 {
				return Value{}, raise("OSError", "Raw stream returned invalid position %d", n)
			}
			return k, nil
		})
		ioDef(cls, "tell", func(r *Runtime, args []Value) (Value, error) {
			st, _, err := r.bufState(args[0], "tell")
			if err != nil {
				return Value{}, err
			}
			pos, err := r.bufRawTell(st)
			if err != nil {
				return Value{}, err
			}
			pos -= int64(len(r.bufReadAvail(st)))
			if wb := r.ioField(st, bfWrite); wb.Kind == model.KByteArray {
				pos += int64(r.baLen(mem.Ref(wb.Payload)))
			}
			return Int(max(pos, 0)), nil
		})
		ioDef(cls, "truncate", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("truncate", args, 1, 2); err != nil {
				return Value{}, err
			}
			st, kind, err := r.bufState(args[0], "truncate")
			if err != nil {
				return Value{}, err
			}
			if err := r.checkBufClosed(st, "truncate of closed file"); err != nil {
				return Value{}, err
			}
			if !r.bufCanWrite(kind) {
				return Value{}, r.unsupported("truncate")
			}
			pos := None
			if len(args) == 2 {
				pos = args[1]
			}
			l, err := r.bufEnter(args[0], st)
			if err != nil {
				return Value{}, err
			}
			defer r.lockRelease(l)
			if err := r.bufFlush(st); err != nil {
				return Value{}, err
			}
			if kind == ioBufRandom {
				if err := r.bufUndoReadAhead(st); err != nil {
					return Value{}, err
				}
			}
			return r.callMethod(r.bufRaw(st), "truncate", pos)
		})
		ioDef(cls, "__getstate__", func(r *Runtime, args []Value) (Value, error) {
			return Value{}, raise("TypeError", "cannot pickle '%s' instances", r.qualName(r.classOf(args[0])))
		})
		ioDef(cls, "__repr__", func(r *Runtime, args []Value) (Value, error) {
			self := args[0]
			tn := r.qualName(r.classOf(self))
			name, err := r.getAttr(self, "name")
			if err != nil {
				if r.errIs(err, "AttributeError") || r.errIs(err, "ValueError") {
					return r.newStr("<" + tn + ">")
				}
				return Value{}, err
			}
			s, err := r.reprGuarded(self, name)
			if err != nil {
				return Value{}, err
			}
			return r.newStr("<" + tn + " name=" + s + ">")
		})
		ioDef(cls, "__sizeof__", func(r *Runtime, args []Value) (Value, error) {
			st, _, err := r.bufState(args[0], "__sizeof__")
			if err != nil {
				return Value{}, err
			}
			return Int(int64(r.sizeOf(args[0]) + r.ioInt(st, bfSize))), nil
		})
		ioMember(cls, "raw", func(r *Runtime, self Value) (Value, error) {
			st, _, err := r.bufState(self, "raw")
			if err != nil {
				return Value{}, err
			}
			return r.bufRaw(st), nil
		})
		finalizingMember(cls)
		for _, name := range []string{"closed", "name", "mode"} {
			ioProp(cls, name, func(r *Runtime, self Value) (Value, error) {
				st, _, err := r.bufState(self, name)
				if err != nil {
					return Value{}, err
				}
				return r.getAttr(r.bufRaw(st), name)
			})
		}
		if kind != ioBufWriter {
			ioDef(cls, "read", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("read", args, 1, 2); err != nil {
					return Value{}, err
				}
				st, kind, err := r.bufState(args[0], "read")
				if err != nil {
					return Value{}, err
				}
				n, err := r.sizeArg(args, 1)
				if err != nil {
					return Value{}, err
				}
				if n < -1 {
					return Value{}, raise("ValueError", "read length must be non-negative or -1")
				}
				if err := r.checkBufClosed(st, "read of closed file"); err != nil {
					return Value{}, err
				}
				// As in CPython, a read the buffer can answer takes no lock.
				if n < 0 || n > len(r.bufUnread(st)) {
					l, err := r.bufEnter(args[0], st)
					if err != nil {
						return Value{}, err
					}
					defer r.lockRelease(l)
					if kind == ioBufRandom {
						if err := r.bufFlush(st); err != nil {
							return Value{}, err
						}
					}
				}
				return r.bufReadN(st, n)
			})
			ioDef(cls, "peek", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("peek", args, 1, 2); err != nil {
					return Value{}, err
				}
				st, kind, err := r.bufState(args[0], "peek")
				if err != nil {
					return Value{}, err
				}
				// As in CPython, the size is only checked.
				if _, err := r.sizeArg(args, 1); err != nil {
					return Value{}, err
				}
				if err := r.checkBufClosed(st, "peek of closed file"); err != nil {
					return Value{}, err
				}
				l, err := r.bufEnter(args[0], st)
				if err != nil {
					return Value{}, err
				}
				defer r.lockRelease(l)
				if kind == ioBufRandom {
					if err := r.bufFlush(st); err != nil {
						return Value{}, err
					}
				}
				b, err := r.bufPeek(st)
				if err != nil {
					return Value{}, err
				}
				return r.newBytes(string(b))
			})
			ioDef(cls, "read1", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("read1", args, 1, 2); err != nil {
					return Value{}, err
				}
				st, kind, err := r.bufState(args[0], "read1")
				if err != nil {
					return Value{}, err
				}
				n, err := r.sizeArg(args, 1)
				if err != nil {
					return Value{}, err
				}
				if err := r.checkBufClosed(st, "read of closed file"); err != nil {
					return Value{}, err
				}
				if n < 0 {
					n = r.ioInt(st, bfSize)
				}
				if n == 0 {
					return r.newBytes("")
				}
				if r.bufUnread(st) == "" {
					l, err := r.bufEnter(args[0], st)
					if err != nil {
						return Value{}, err
					}
					defer r.lockRelease(l)
					if kind == ioBufRandom {
						if err := r.bufFlush(st); err != nil {
							return Value{}, err
						}
					}
				}
				if have := r.bufReadAvail(st); len(have) > 0 {
					k := min(n, len(have))
					r.ioSetInt(st, bfReadPos, r.ioInt(st, bfReadPos)+k)
					return r.newBytes(string(have[:k]))
				}
				chunk, ok, err := r.rawRead(st, n)
				if err != nil {
					return Value{}, err
				}
				if !ok {
					return None, nil
				}
				return r.newBytes(string(chunk))
			})
			for _, name := range []string{"readinto", "readinto1"} {
				one := name == "readinto1"
				ioDef(cls, name, func(r *Runtime, args []Value) (Value, error) {
					if err := arity(name, args, 2, 2); err != nil {
						return Value{}, err
					}
					st, kind, err := r.bufState(args[0], name)
					if err != nil {
						return Value{}, err
					}
					if err := r.checkBufClosed(st, "readinto of closed file"); err != nil {
						return Value{}, err
					}
					want, err := r.length(args[1])
					if err != nil {
						return Value{}, err
					}
					if n := len(r.bufUnread(st)); n == 0 || n < want {
						l, err := r.bufEnter(args[0], st)
						if err != nil {
							return Value{}, err
						}
						defer r.lockRelease(l)
						if kind == ioBufRandom {
							if err := r.bufFlush(st); err != nil {
								return Value{}, err
							}
						}
					}
					var got []byte
					for len(got) < want {
						have := r.bufReadAvail(st)
						if len(have) > 0 {
							k := min(len(have), want-len(got))
							got = append(got, have[:k]...)
							r.ioSetInt(st, bfReadPos, r.ioInt(st, bfReadPos)+k)
							if len(got) == want || one {
								break
							}
						}
						if want-len(got) > r.ioInt(st, bfSize) {
							chunk, ok, err := r.rawRead(st, want-len(got))
							if err != nil {
								return Value{}, err
							}
							if !ok || len(chunk) == 0 {
								break
							}
							got = append(got, chunk...)
						} else if !(one && len(got) > 0) {
							b, err := r.bufPeek(st)
							if err != nil {
								return Value{}, err
							}
							if len(b) == 0 {
								break
							}
						}
						if one && len(got) > 0 {
							break
						}
					}
					k, err := r.writeInto(args[1], got)
					return Int(int64(k)), err
				})
			}
			ioDef(cls, "readline", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("readline", args, 1, 2); err != nil {
					return Value{}, err
				}
				st, kind, err := r.bufState(args[0], "readline")
				if err != nil {
					return Value{}, err
				}
				limit, err := r.sizeArg(args, 1)
				if err != nil {
					return Value{}, err
				}
				if err := r.checkBufClosed(st, "readline of closed file"); err != nil {
					return Value{}, err
				}
				return r.bufLine(args[0], st, kind, limit)
			})
			ioDef(cls, "__next__", func(r *Runtime, args []Value) (Value, error) {
				st, kind, err := r.bufState(args[0], "__next__")
				if err != nil {
					return Value{}, err
				}
				if err := r.checkBufClosed(st, "readline of closed file"); err != nil {
					return Value{}, err
				}
				line, err := r.bufLine(args[0], st, kind, -1)
				if err != nil {
					return Value{}, err
				}
				if r.bytesOf(line) == "" {
					return Value{}, raise("StopIteration", "")
				}
				return line, nil
			})
		}
		if kind != ioBufReader {
			ioDef(cls, "write", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("write", args, 2, 2); err != nil {
					return Value{}, err
				}
				st, kind, err := r.bufState(args[0], "write")
				if err != nil {
					return Value{}, err
				}
				if args[1].Kind == value.KindString {
					return Value{}, raise("TypeError", "a bytes-like object is required, not 'str'")
				}
				data, err := r.ioBuffer(args[1], "")
				if err != nil {
					return Value{}, err
				}
				l, err := r.bufEnter(args[0], st)
				if err != nil {
					return Value{}, err
				}
				defer r.lockRelease(l)
				// Checked holding the lock: another thread may have closed the file meanwhile.
				if closed, err := r.bufClosed(st); err != nil {
					return Value{}, err
				} else if closed {
					return Value{}, raise("ValueError", "write to closed file")
				}
				if kind == ioBufRandom {
					if err := r.bufUndoReadAhead(st); err != nil {
						return Value{}, err
					}
				}
				return r.bufWrite(st, data)
			})
		}
	}

	// BufferedRWPair: a BufferedReader and a BufferedWriter over two raw streams.
	ioNewDef("BufferedRWPair", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "BufferedRWPair.__new__(): not enough arguments")
		}
		return r.ioNew(args[0], ioBufRWPair, None, rawInt(0), None, rawInt(0), None, rawInt(0), rawInt(0), None, None, None)
	})
	ioDef("BufferedRWPair", "__init__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) < 3 || len(args) > 4 {
			return Value{}, raise("TypeError", "BufferedRWPair expected 2 or 3 arguments, got %d", len(args)-1)
		}
		st, err := r.ioState(args[0], ioBufRWPair, "__init__")
		if err != nil {
			return Value{}, err
		}
		size := Int(ioDefaultBufferSize)
		if len(args) == 4 {
			size = args[3]
		}
		if err := r.checkBool(args[1], "readable", "File or stream is not readable."); err != nil {
			return Value{}, err
		}
		if err := r.checkBool(args[2], "writable", "File or stream is not writable."); err != nil {
			return Value{}, err
		}
		rc, err := r.ioClass("BufferedReader")
		if err != nil {
			return Value{}, err
		}
		wc, err := r.ioClass("BufferedWriter")
		if err != nil {
			return Value{}, err
		}
		reader, err := r.call(rc, []Value{args[1], size})
		if err != nil {
			return Value{}, err
		}
		r.hold(reader)
		writer, err := r.call(wc, []Value{args[2], size})
		if err != nil {
			return Value{}, err
		}
		r.ioSetField(st, bfReader, reader)
		r.ioSetField(st, bfWriter, writer)
		r.ioSetInt(st, bfOK, 1)
		return None, nil
	})
	pairState := func(r *Runtime, self Value, method string) (mem.Ref, error) {
		st, err := r.ioState(self, ioBufRWPair, method)
		if err != nil {
			return 0, err
		}
		if r.ioInt(st, bfOK) == 0 {
			return 0, raise("ValueError", "I/O operation on uninitialized object")
		}
		return st, nil
	}
	for _, m := range []struct {
		name   string
		writer bool
	}{{"read", false}, {"peek", false}, {"read1", false}, {"readinto", false}, {"readinto1", false}, {"readable", false},
		{"write", true}, {"flush", true}, {"writable", true}} {
		ioDef("BufferedRWPair", m.name, func(r *Runtime, args []Value) (Value, error) {
			st, err := pairState(r, args[0], m.name)
			if err != nil {
				return Value{}, err
			}
			target := r.ioField(st, bfReader)
			if m.writer {
				target = r.ioField(st, bfWriter)
			}
			if m.name == "read" && len(args) == 2 && args[1].Kind == model.KNone {
				args = []Value{args[0], Int(-1)}
			}
			return r.callMethod(target, m.name, args[1:]...)
		})
	}
	ioDef("BufferedRWPair", "close", func(r *Runtime, args []Value) (Value, error) {
		st, err := pairState(r, args[0], "close")
		if err != nil {
			return Value{}, err
		}
		_, werr := r.callMethod(r.ioField(st, bfWriter), "close")
		pe := r.fly(werr)
		_, rerr := r.callMethod(r.ioField(st, bfReader), "close")
		if werr != nil && rerr != nil {
			r.chainContext(rerr, werr)
		}
		r.landed(pe)
		if werr != nil {
			if rerr != nil {
				return Value{}, rerr
			}
			return Value{}, werr
		}
		return None, rerr
	})
	ioDef("BufferedRWPair", "isatty", func(r *Runtime, args []Value) (Value, error) {
		st, err := pairState(r, args[0], "isatty")
		if err != nil {
			return Value{}, err
		}
		v, err := r.callMethod(r.ioField(st, bfWriter), "isatty")
		if err != nil {
			return Value{}, err
		}
		if t, err := r.truth(v); err != nil || t {
			return v, err
		}
		return r.callMethod(r.ioField(st, bfReader), "isatty")
	})
	ioProp("BufferedRWPair", "closed", func(r *Runtime, self Value) (Value, error) {
		st, err := pairState(r, self, "closed")
		if err != nil {
			return Value{}, err
		}
		return r.getAttr(r.ioField(st, bfWriter), "closed")
	})
}

// chainContext makes cause the __context__ of err's exception, as an exception raised while another
// is being handled gets it.
func (r *Runtime) chainContext(err, cause error) {
	exc, ok := r.caught(err.(*PyError))
	if !ok {
		return
	}
	if prev, ok := r.caught(cause.(*PyError)); ok {
		r.setExcField(mem.Ref(exc.Payload), excContextF, prev)
	}
}

func init() { lazyInits = append(lazyInits, lazyInit27) }
