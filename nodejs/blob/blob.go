// Package blob is the File API's Blob and File, node's flavour: a blob is a list of immutable parts,
// bytes or a range of a file as it was when the blob was made, which slices share. A file's part is
// read through the host. It also keeps the blob: URLs URL.createObjectURL hands out.
package blob

import (
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/textcodec"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// part is a range of a blob: bytes, or a file's, as it was when the blob was made.
type part struct {
	data []byte
	file *fileSource
	off  int64
	n    int64
}

type fileSource struct {
	path    string
	size    int64
	modTime time.Time
}

func (p part) len() int64 {
	if p.file != nil {
		return p.n
	}
	return int64(len(p.data))
}

// Data is a Blob's (or File's) Go data: its parts, its type, and a File's name and lastModified.
type Data struct {
	parts        []part
	size         int64
	typ          string
	file         bool
	name         string
	lastModified float64
}

// Size is the blob's size in bytes.
func (d *Data) Size() int64 { return d.size }

// Type is the blob's type.
func (d *Data) Type() string { return d.typ }

// IsFile reports whether the blob is a File.
func (d *Data) IsFile() bool { return d.file }

// Name is a File's name ("" for a Blob).
func (d *Data) Name() string { return d.name }

func (d *Data) inMemory() bool {
	for _, p := range d.parts {
		if p.file != nil {
			return false
		}
	}
	return true
}

// Bytes is the blob's bytes when every part is in memory.
func (d *Data) Bytes() ([]byte, bool) {
	if !d.inMemory() {
		return nil, false
	}
	if len(d.parts) == 1 {
		return d.parts[0].data, true
	}
	out := make([]byte, 0, d.size)
	for _, p := range d.parts {
		out = append(out, p.data...)
	}
	return out, true
}

// slice is the parts in [start, end), as node's DataQueue slices its entries: from the one start is
// in, or at the end of (an empty piece of it then), until the length is taken.
func (d *Data) slice(start, end int64) *Data {
	start = min(start, d.size)
	left := max(min(end, d.size)-start, 0)
	out := &Data{}
	for _, p := range d.parts {
		if left == 0 {
			break
		}
		n := p.len()
		if start > n {
			start -= n
			continue
		}
		take := min(left, n-start)
		q := p
		if p.file != nil {
			q.off, q.n = p.off+start, take
		} else {
			q.data = p.data[start : start+take]
		}
		out.parts = append(out.parts, q)
		out.size += take
		left -= take
		start = 0
	}
	return out
}

// Clone is the blob as postMessage and structuredClone copy it: the same parts.
func (d *Data) Clone(r *js.Runtime) (js.Value, error) {
	c := *d
	return New(r, &c)
}

// New makes a Blob (a File when d says so) carrying d.
func New(r *js.Runtime, d *Data) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	if d.file {
		return s.file.New(d)
	}
	return s.blob.New(d)
}

// FromBytes is a Blob of b, of type typ.
func FromBytes(r *js.Runtime, b []byte, typ string) (js.Value, error) {
	return New(r, &Data{parts: []part{{data: b}}, size: int64(len(b)), typ: typ})
}

// Of is the Data of a Blob or File.
func Of(r *js.Runtime, v js.Value) (*Data, bool) { return webidl.Data[*Data](r, v) }

// state is one runtime's interfaces and blob: URL store.
type state struct {
	r          *js.Runtime
	blob, file *webidl.Class
	pull       js.Value // the stream source's pull, bound to each stream's reader state
	// hop is a read's next pull of its reader, a microtask; asText and asBytes are text()'s and
	// bytes()' reactions to the arrayBuffer read.
	hop, asText, asBytes js.Value
	mu                   sync.Mutex
	stored               map[string]storedBlob
}

type storedBlob struct {
	d *Data
}

type stateKey struct{}

func get(r *js.Runtime) (*state, error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	s := &state{r: r, stored: map[string]storedBlob{}}
	r.SetData(stateKey{}, s)
	if err := r.Unscoped(s.init); err != nil {
		r.SetData(stateKey{}, nil)
		return nil, err
	}
	return s, nil
}

// disallowedType is node's /[^\u{0020}-\u{007E}]/u: a type with any such character is "".
func normalizeType(t string) string {
	for i := 0; i < len(t); i++ {
		if t[i] < 0x20 || t[i] > 0x7E {
			return ""
		}
	}
	return strings.ToLower(t)
}

// parts is the BlobPart sequence: each a Blob, a BufferSource (copied) or a string (UTF-8, its line
// endings native when endings says so).
func (s *state) partsOf(seq js.Value, native bool) ([]part, int64, error) {
	r := s.r
	items, err := r.Iterate(seq)
	if err != nil {
		return nil, 0, err
	}
	var out []part
	var size int64
	for _, it := range items {
		if d, ok := Of(r, it); ok {
			out = append(out, d.parts...)
			size += d.size
			continue
		}
		if b, ok := r.Bytes(it); ok && it.IsObject() {
			out = append(out, part{data: append([]byte(nil), b...)})
			size += int64(len(b))
			continue
		}
		str, err := webidl.USVString(it)
		if err != nil {
			return nil, 0, err
		}
		if native && runtime.GOOS == "windows" {
			str = strings.ReplaceAll(strings.ReplaceAll(str, "\r\n", "\n"), "\n", "\r\n")
		}
		out = append(out, part{data: []byte(str)})
		size += int64(len(str))
	}
	return out, size, nil
}

// options reads a BlobPropertyBag: type and endings.
func (s *state) options(opts js.Value) (typ string, native bool, err error) {
	r := s.r
	if !webidl.IsDictionary(opts) && !opts.IsFunction() {
		return "", false, webidl.InvalidArgType(r, "options", "of type object", opts)
	}
	t, err := webidl.Dictionary(opts, "type")
	if err != nil {
		return "", false, err
	}
	e, err := webidl.Dictionary(opts, "endings")
	if err != nil {
		return "", false, err
	}
	if !e.IsUndefined() {
		es, err := e.ToString()
		if err != nil {
			return "", false, err
		}
		if es != "transparent" && es != "native" {
			return "", false, webidl.InvalidArgValue(r, "options.endings", e, "is invalid")
		}
		native = es == "native"
	}
	if !t.IsUndefined() {
		if typ, err = t.ToString(); err != nil {
			return "", false, err
		}
	}
	return normalizeType(typ), native, nil
}

func (s *state) isSequence(v js.Value) bool {
	if !v.IsObject() {
		return false
	}
	sym, err := s.r.Symbol("iterator")
	if err != nil {
		return false
	}
	f, err := v.GetKey(sym)
	return err == nil && f.IsFunction()
}

func (s *state) init() error {
	r := s.r
	var err error
	if s.blob, err = webidl.NewClass(r, "Blob", 0, func(call js.FunctionCall) (any, error) {
		sources := call.Argument(0)
		if len(call.Arguments) > 0 && !sources.IsUndefined() && !s.isSequence(sources) {
			return nil, webidl.InvalidArgType(r, "sources", "a sequence", sources)
		}
		typ, native, err := s.options(call.Argument(1))
		if err != nil {
			return nil, err
		}
		d := &Data{typ: typ}
		if !sources.IsUndefined() {
			if d.parts, d.size, err = s.partsOf(sources, native); err != nil {
				return nil, err
			}
		}
		if d.size > math.MaxUint32 {
			return nil, webidl.Coded(r, "RangeError", "ERR_BUFFER_TOO_LARGE", "Cannot create a Buffer larger than 0xffffffff bytes")
		}
		return d, nil
	}); err != nil {
		return err
	}
	this := func(call js.FunctionCall) (*Data, error) { return webidl.This[*Data](r, call.This, "Blob") }
	// lib/internal/blob.js's order: type, size, slice, arrayBuffer, text, bytes, stream.
	c := s.blob
	if err := c.Attribute("type", func(call js.FunctionCall) (js.Value, error) {
		d, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(d.typ)
	}, nil); err != nil {
		return err
	}
	if err := c.Attribute("size", func(call js.FunctionCall) (js.Value, error) {
		d, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(d.size)
	}, nil); err != nil {
		return err
	}
	if err := c.Method("slice", 0, func(call js.FunctionCall) (js.Value, error) {
		d, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		rel := func(v js.Value, def int64) (int64, error) {
			if v.IsUndefined() {
				return def, nil
			}
			n, err := v.ToInteger()
			if err != nil {
				return 0, err
			}
			if n < 0 {
				return max(d.size+n, 0), nil
			}
			return min(n, d.size), nil
		}
		start, err := rel(call.Argument(0), 0)
		if err != nil {
			return js.Value{}, err
		}
		end, err := rel(call.Argument(1), d.size)
		if err != nil {
			return js.Value{}, err
		}
		typ := ""
		if ct := call.Argument(2); !ct.IsUndefined() {
			if typ, err = ct.ToString(); err != nil {
				return js.Value{}, err
			}
			typ = normalizeType(typ)
		}
		out := d.slice(start, max(end, start))
		out.typ = typ
		return s.blob.New(out)
	}); err != nil {
		return err
	}
	for _, m := range []struct {
		name string
		kind int
	}{{"arrayBuffer", readArrayBuffer}, {"text", readText}, {"bytes", readBytes}} {
		if err := c.Method(m.name, 0, func(call js.FunctionCall) (js.Value, error) {
			d, ok := Of(r, call.This)
			if !ok {
				e := webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type Blob")
				return rejectedWith(r, e)
			}
			return s.read(d, m.kind)
		}); err != nil {
			return err
		}
	}
	if err := c.Method("stream", 0, func(call js.FunctionCall) (js.Value, error) {
		d, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return s.stream(d)
	}); err != nil {
		return err
	}
	if err := webidl.DefineInspect(r, c.Proto, webidl.InspectNested, func(this js.Value) (string, js.Value, error) {
		d, ok := Of(r, this)
		if !ok {
			return "", js.Value{}, nil
		}
		o, err := r.NewObject()
		if err != nil {
			return "", js.Value{}, err
		}
		if err := o.Set("size", d.size); err != nil {
			return "", js.Value{}, err
		}
		if err := o.Set("type", d.typ); err != nil {
			return "", js.Value{}, err
		}
		if d.file {
			if err := o.Set("name", d.name); err != nil {
				return "", js.Value{}, err
			}
			if err := o.Set("lastModified", d.lastModified); err != nil {
				return "", js.Value{}, err
			}
			return "File", o, nil
		}
		return "Blob", o, nil
	}); err != nil {
		return err
	}

	if s.file, err = webidl.NewClass(r, "File", 2, func(call js.FunctionCall) (any, error) {
		if len(call.Arguments) < 2 {
			return nil, webidl.Coded(r, "TypeError", "ERR_MISSING_ARGS", "The \"fileBits\" and \"fileName\" arguments must be specified")
		}
		bits := call.Argument(0)
		if !s.isSequence(bits) {
			return nil, webidl.InvalidArgType(r, "sources", "a sequence", bits)
		}
		name, err := webidl.USVString(call.Argument(1))
		if err != nil {
			return nil, err
		}
		opts := call.Argument(2)
		typ, native, err := s.options(opts)
		if err != nil {
			return nil, err
		}
		lm := float64(time.Now().UnixMilli())
		if v, err := webidl.Dictionary(opts, "lastModified"); err != nil {
			return nil, err
		} else if !v.IsUndefined() {
			n, err := v.ToNumber()
			if err != nil {
				return nil, err
			}
			if math.IsNaN(n) || math.IsInf(n, 0) {
				n = 0
			}
			lm = math.Trunc(n)
		}
		d := &Data{typ: typ, file: true, name: name, lastModified: lm}
		if d.parts, d.size, err = s.partsOf(bits, native); err != nil {
			return nil, err
		}
		return d, nil
	}); err != nil {
		return err
	}
	if err := s.file.Extends(s.blob.Ctor); err != nil {
		return err
	}
	fileThis := func(call js.FunctionCall) (*Data, error) {
		d, ok := Of(r, call.This)
		if !ok || !d.file {
			return nil, webidl.Coded(r, "TypeError", "ERR_INVALID_THIS", "Value of \"this\" must be of type File")
		}
		return d, nil
	}
	if err := s.file.Attribute("name", func(call js.FunctionCall) (js.Value, error) {
		d, err := fileThis(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(d.name)
	}, nil); err != nil {
		return err
	}
	if err := s.file.Attribute("lastModified", func(call js.FunctionCall) (js.Value, error) {
		d, err := fileThis(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(d.lastModified)
	}, nil); err != nil {
		return err
	}
	if s.pull, err = r.NewFunction("pull", s.pullFn); err != nil {
		return err
	}
	if s.hop, err = r.NewFunction("", s.hopFn); err != nil {
		return err
	}
	if s.asText, err = r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
		b, _ := r.Bytes(call.Argument(0))
		return r.ToValue(textcodec.DecodeUTF8(b))
	}); err != nil {
		return err
	}
	s.asBytes, err = r.NewFunction("", func(call js.FunctionCall) (js.Value, error) { return s.u8(call.Argument(0)) })
	return err
}

const (
	readArrayBuffer = iota
	readBytes
	readText
)

func rejectedWith(r *js.Runtime, err error) (js.Value, error) {
	var ex *js.Exception
	if !errors.As(err, &ex) {
		return js.Value{}, err
	}
	p, perr := r.NewPendingPromise()
	if perr != nil {
		return js.Value{}, perr
	}
	return p, r.RejectPromise(p, ex.Value())
}

// read is arrayBuffer(), bytes() or text(): a promise for the blob's bytes in that form, text() and
// bytes() a reaction to arrayBuffer's, as node's are.
func (s *state) read(d *Data, kind int) (js.Value, error) {
	p, err := s.arrayBuffer(d)
	if err != nil || kind == readArrayBuffer {
		return p, err
	}
	as := s.asText
	if kind == readBytes {
		as = s.asBytes
	}
	return s.r.PromiseThen(p, as, js.Value{})
}

var hopPromise = js.NewPrivate("blob read promise")

// readHops is an in-memory read under way: its bytes, and the pulls of its reader still to come.
type readHops struct {
	b    []byte
	left int
}

// arrayBuffer is node's arrayBuffer(blob): its reader pulled until it ends, a microtask between
// pulls. A reader hands over each in-memory entry and then moves past it, 2n-1 microtasks for n
// entries; a file's parts are read off the loop.
func (s *state) arrayBuffer(d *Data) (js.Value, error) {
	r := s.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	settle := func(b []byte, rerr error) error {
		if rerr != nil {
			e, err := notReadable(r)
			if err != nil {
				return err
			}
			return r.RejectPromise(p, e)
		}
		ab, err := r.NewArrayBuffer(b)
		if err != nil {
			return err
		}
		return r.ResolvePromise(p, ab)
	}
	if b, ok := d.Bytes(); ok {
		if len(d.parts) == 0 {
			return p, settle(b, nil)
		}
		null, err := r.ToValue(nil)
		if err != nil {
			return js.Value{}, err
		}
		h, err := r.NewHostObject(null, &readHops{b: b, left: 2*len(d.parts) - 1})
		if err != nil {
			return js.Value{}, err
		}
		if err := h.SetPrivate(hopPromise, p); err != nil {
			return js.Value{}, err
		}
		return p, r.QueueJobWith(s.hop, h)
	}
	hs := nodehost.Of(r)
	parts := d.parts
	return p, later(r, func() ([]byte, error) {
		out := make([]byte, 0, d.size)
		for _, pt := range parts {
			if pt.file == nil {
				out = append(out, pt.data...)
				continue
			}
			b, err := readFile(hs, pt.file, pt.off, pt.n)
			if err != nil {
				return nil, err
			}
			out = append(out, b...)
		}
		return out, nil
	}, settle)
}

// hopFn is a read's microtask: the next pull of its reader, the last one settling the read.
func (s *state) hopFn(call js.FunctionCall) (js.Value, error) {
	r := s.r
	h := call.Argument(0)
	d, ok := r.HostData(h)
	rd, _ := d.(*readHops)
	if !ok || rd == nil {
		return js.Value{}, nil
	}
	if rd.left--; rd.left > 0 {
		return js.Value{}, r.QueueJobWith(s.hop, h)
	}
	p, err := h.GetPrivate(hopPromise)
	if err != nil {
		return js.Value{}, err
	}
	ab, err := r.NewArrayBuffer(rd.b)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.ResolvePromise(p, ab)
}

// bytes is a Uint8Array over a new ArrayBuffer of b.
func (s *state) bytes(b []byte) (js.Value, error) {
	ab, err := s.r.NewArrayBuffer(b)
	if err != nil {
		return js.Value{}, err
	}
	return s.u8(ab)
}

func (s *state) u8(ab js.Value) (js.Value, error) {
	u8, err := s.r.Get("Uint8Array")
	if err != nil {
		return js.Value{}, err
	}
	return s.r.New(u8, ab)
}

// streamState is a Blob stream's reader: the parts, and the next to hand over.
type streamState struct {
	parts []part
	next  int
	off   int64 // how much of parts[next], a file's, was read
}

// fileChunk is how much of a file a blob's stream reads at a time, as node's file entries do.
const fileChunk = 64 << 10

// stream is Blob.stream(): a byte stream handing over the blob a part at a time.
func (s *state) stream(d *Data) (js.Value, error) {
	r := s.r
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	st, err := r.NewHostObject(null, &streamState{parts: d.parts})
	if err != nil {
		return js.Value{}, err
	}
	pull, err := r.Bind(s.pull, 1, st)
	if err != nil {
		return js.Value{}, err
	}
	return webstreams.NewByteStream(r, pull, js.Value{})
}

// pullFn(state, controller) enqueues the next part, or closes the stream after the last.
func (s *state) pullFn(call js.FunctionCall) (js.Value, error) {
	r := s.r
	stv, controller := call.Argument(0), call.Argument(1)
	st, ok := webidl.Data[*streamState](r, stv)
	if !ok {
		return js.Value{}, nil
	}
	for st.next < len(st.parts) && st.parts[st.next].len() == 0 {
		st.next++
	}
	if st.next >= len(st.parts) {
		return js.Value{}, webstreams.Close(r, controller)
	}
	pt := st.parts[st.next]
	if pt.file == nil {
		st.next++
		chunk, err := s.bytes(append([]byte(nil), pt.data...))
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, webstreams.Enqueue(r, controller, chunk)
	}
	off, n := pt.off+st.off, min(pt.n-st.off, fileChunk)
	if st.off += n; st.off >= pt.n {
		st.next, st.off = st.next+1, 0
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	hs := nodehost.Of(r)
	return p, later(r, func() ([]byte, error) { return readFile(hs, pt.file, off, n) }, func(b []byte, rerr error) error {
		if rerr != nil {
			e, err := notReadable(r)
			if err != nil {
				return err
			}
			if err := webstreams.Error(r, controller, e); err != nil {
				return err
			}
			return r.RejectPromise(p, e)
		}
		chunk, err := s.bytes(b)
		if err != nil {
			return err
		}
		if err := webstreams.Enqueue(r, controller, chunk); err != nil {
			return err
		}
		return r.ResolvePromise(p, js.Value{})
	})
}

// later runs work off the loop and done with its outcome on the loop; without a loop, work runs
// in place and done from a job.
func later(r *js.Runtime, work func() ([]byte, error), done func([]byte, error) error) error {
	loop := eventloop.Get(r)
	if loop == nil {
		b, err := work()
		job, jerr := r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return js.Value{}, done(b, err) })
		if jerr != nil {
			return jerr
		}
		return r.QueueJob(job)
	}
	h := loop.NewHandle()
	go func() {
		b, err := work()
		h.PostCallback(func(*js.Runtime) error {
			h.Close()
			return done(b, err)
		})
	}()
	return nil
}

// notReadable is the DOMException a failed read of a file's part rejects with.
func notReadable(r *js.Runtime) (js.Value, error) {
	m, err := builtin.Require(r, "internal/per_context/domexception")
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := m.Get("DOMException")
	if err != nil {
		return js.Value{}, err
	}
	msg, err := r.ToValue("The blob could not be read")
	if err != nil {
		return js.Value{}, err
	}
	name, err := r.ToValue("NotReadableError")
	if err != nil {
		return js.Value{}, err
	}
	return r.New(ctor, msg, name)
}

// readFile reads n bytes at off of a file's part through the host, the path resolved against the
// working directory of now; a file whose size or modification time changed since the blob was
// made fails with EINVAL, as node's file entries refuse a modified file.
func readFile(hs *nodehost.State, src *fileSource, off, n int64) ([]byte, error) {
	p, err := hs.Abs(src.path)
	if err != nil {
		return nil, err
	}
	fi, err := hs.Host.FS.Stat(p)
	if err != nil {
		return nil, err
	}
	if fi.Size() != src.size || !fi.ModTime().Equal(src.modTime) {
		return nil, syscall.EINVAL
	}
	f, err := hs.Host.FS.OpenFile(p, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
		return nil, err
	}
	return buf, nil
}

// FromFile is node_blob.cc's BlobFromFilePath (fs.openAsBlob): a Blob of type typ, as given, over
// the file at path as it is now, read when the blob is; the error is the stat's.
func FromFile(r *js.Runtime, path, typ string) (js.Value, error) {
	hs := nodehost.Of(r)
	p, err := hs.Abs(path)
	if err != nil {
		return js.Value{}, err
	}
	fi, err := hs.Host.FS.Stat(p)
	if err != nil {
		return js.Value{}, err
	}
	src := &fileSource{path: path, size: fi.Size(), modTime: fi.ModTime()}
	return New(r, &Data{parts: []part{{file: src, n: fi.Size()}}, size: fi.Size(), typ: typ})
}

// ── blob: URLs ──────────────────────────────────────────────────────────────────────────────────

// CreateObjectURL is URL.createObjectURL(blob): "blob:nodedata:<uuid>", the id drawn from the
// host's entropy.
func CreateObjectURL(r *js.Runtime, v js.Value) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	d, ok := Of(r, v)
	if !ok {
		return js.Value{}, webidl.InvalidArgType(r, "obj", "an instance of Blob", v)
	}
	ent := hostos.EntropyReader(r.Host())
	if ent == nil {
		return js.Value{}, webidl.Coded(r, "Error", "ERR_NO_CRYPTO", "Node.js is not compiled with OpenSSL crypto support")
	}
	var u [16]byte
	if _, err := io.ReadFull(ent, u[:]); err != nil {
		return js.Value{}, err
	}
	u[6] = u[6]&0x0F | 0x40
	u[8] = u[8]&0x3F | 0x80
	h := hex.EncodeToString(u[:])
	id := h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
	s.mu.Lock()
	s.stored[id] = storedBlob{d: d}
	s.mu.Unlock()
	return r.ToValue("blob:nodedata:" + id)
}

// RevokeObjectURL is URL.revokeObjectURL(url).
func RevokeObjectURL(r *js.Runtime, u string) error {
	s, err := get(r)
	if err != nil {
		return err
	}
	if id, ok := objectURLID(u); ok {
		s.mu.Lock()
		delete(s.stored, id)
		s.mu.Unlock()
	}
	return nil
}

// ResolveObjectURL is buffer.resolveObjectURL(url): the Blob stored under a blob:nodedata: URL, or
// undefined.
func ResolveObjectURL(r *js.Runtime, u string) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	id, ok := objectURLID(u)
	if !ok {
		return js.Value{}, nil
	}
	s.mu.Lock()
	st, ok := s.stored[id]
	s.mu.Unlock()
	if !ok {
		return js.Value{}, nil
	}
	c := *st.d
	c.file, c.name, c.lastModified = false, "", 0
	return s.blob.New(&c)
}

// objectURLID is the id of a blob:nodedata:<id> URL (its search and fragment ignored).
func objectURLID(u string) (string, bool) {
	const prefix = "blob:nodedata:"
	if !strings.HasPrefix(u, prefix) {
		return "", false
	}
	id := u[len(prefix):]
	if i := strings.IndexAny(id, "?#"); i >= 0 {
		id = id[:i]
	}
	return id, id != ""
}

// ── module wiring ───────────────────────────────────────────────────────────────────────────────

// Classes are the Blob and File interface objects.
func Classes(r *js.Runtime) (blobCtor, fileCtor js.Value, err error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	return s.blob.Ctor, s.file.Ctor, nil
}

func init() {
	buffer.RegisterExport("Blob", func(r *js.Runtime) (js.Value, error) {
		b, _, err := Classes(r)
		return b, err
	})
	buffer.RegisterExport("File", func(r *js.Runtime) (js.Value, error) {
		_, f, err := Classes(r)
		return f, err
	})
	buffer.RegisterExport("resolveObjectURL", func(r *js.Runtime) (js.Value, error) {
		f, err := r.NewFunction("resolveObjectURL", func(call js.FunctionCall) (js.Value, error) {
			u, err := call.Argument(0).ToString()
			if err != nil {
				return js.Value{}, err
			}
			return ResolveObjectURL(r, u)
		})
		if err != nil {
			return js.Value{}, err
		}
		return f, r.MakeConstructor(f, 1)
	})
	// node's own JS still loaded (the stream helpers) asks for these by id.
	require.RegisterCoreModule("internal/blob", func(r *js.Runtime, module js.Value) error {
		b, _, err := Classes(r)
		if err != nil {
			return err
		}
		o, err := r.NewObject()
		if err != nil {
			return err
		}
		isBlob, err := r.NewFunction("isBlob", func(call js.FunctionCall) (js.Value, error) {
			_, ok := Of(r, call.Argument(0))
			return r.ToValue(ok)
		})
		if err != nil {
			return err
		}
		if err := o.Set("Blob", b); err != nil {
			return err
		}
		if err := o.Set("isBlob", isBlob); err != nil {
			return err
		}
		return module.Set("exports", o)
	})
	require.RegisterCoreModule("internal/file", func(r *js.Runtime, module js.Value) error {
		_, f, err := Classes(r)
		if err != nil {
			return err
		}
		o, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := o.Set("File", f); err != nil {
			return err
		}
		return module.Set("exports", o)
	})
}
