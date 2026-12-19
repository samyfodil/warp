package v8

import (
	"bytes"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

var builtinRequire = builtin.Require

// numericValues reads getHeapSnapshotOptions' Uint8Array: [exposeInternals, exposeNumericValues].
func numericValues(r *js.Runtime, opts js.Value) bool {
	b, ok := r.Bytes(opts)
	return ok && len(b) > 1 && b[1] != 0
}

func heapUtilsBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "triggerHeapSnapshot", func(call js.FunctionCall) (js.Value, error) {
		return triggerHeapSnapshot(r, call.Argument(0), numericValues(r, call.Argument(1)))
	})
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "createHeapSnapshotStream", func(call js.FunctionCall) (js.Value, error) {
		return createHeapSnapshotStream(r, numericValues(r, call.Argument(0)))
	})
	return o, err
}

// createHeapSnapshotStream takes a snapshot now, and is the handle whose readStart hands it over.
func createHeapSnapshotStream(r *js.Runtime, numbers bool) (js.Value, error) {
	data, err := HeapSnapshot(r, numbers)
	if err != nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", err.Error()))
	}
	return NewHeapSnapshotStream(r, data)
}

// triggerHeapSnapshot writes a snapshot to name, a path as a string or its bytes, or to a diagnostic
// file name in the working directory when name is undefined, and returns the name.
func triggerHeapSnapshot(r *js.Runtime, name js.Value, numbers bool) (js.Value, error) {
	var path string
	if name.IsUndefined() {
		path = diagnosticFilename(r, "Heap", "heapsnapshot")
	} else if b, ok := r.Bytes(name); ok {
		path = string(b)
	} else {
		path = name.String()
	}
	if err := writeSnapshotFile(r, path, numbers); err != nil {
		return js.Value{}, err
	}
	if name.IsUndefined() {
		return r.ToValue(path)
	}
	return name, nil
}

// HeapSnapshot is a snapshot of r's heap in V8's .heapsnapshot format.
func HeapSnapshot(r *js.Runtime, numericValues bool) ([]byte, error) {
	var buf bytes.Buffer
	if err := r.WriteHeapSnapshot(&buf, numericValues); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// NewHeapSnapshotStream is heap::CreateHeapSnapshotStream: a HeapSnapshotStream of r over data, as
// a worker's snapshot reaches its parent.
func NewHeapSnapshotStream(r *js.Runtime, data []byte) (js.Value, error) {
	proto, err := snapshotPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	return newSnapshotStream(r, proto, data)
}

func newSnapshotStream(r *js.Runtime, proto js.Value, data []byte) (js.Value, error) {
	loop := eventloop.Get(r)
	if loop == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "a heap snapshot stream needs an event loop"))
	}
	s := &snapshotStream{data: data}
	obj, err := r.NewHostObject(proto, s)
	if err != nil {
		return js.Value{}, err
	}
	s.Common = streambase.Common{Loop: loop, R: r}
	if s.Wrap, err = loop.NewAsyncWrap(obj, eventloop.Provider("HEAPSNAPSHOT")); err != nil {
		return js.Value{}, err
	}
	s.Wrap.MakeWeak()
	return obj, nil
}

// snapshotStream is node's HeapSnapshotStream: readStart emits the snapshot in 64 KiB chunks, then
// the end.
type snapshotStream struct {
	streambase.Common
	data []byte
	done bool
}

type snapshotProtoKey struct{}

// snapshotPrototype is HeapSnapshotStream.prototype: AsyncWrap's, with StreamBase's methods.
func snapshotPrototype(r *js.Runtime) (js.Value, error) {
	if p, ok := r.Data(snapshotProtoKey{}).(js.Value); ok {
		return p, nil
	}
	p, err := newSnapshotPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	p = p.Keep()
	r.SetData(snapshotProtoKey{}, p)
	return p, nil
}

func newSnapshotPrototype(r *js.Runtime) (js.Value, error) {
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewConstructor("HeapSnapshotStream", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal constructor"))
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	return proto, streambase.AddStreamBaseMethods(r, proto)
}

func (s *snapshotStream) FD() int       { return -1 }
func (s *snapshotStream) ReadStop() int { return 0 }

// ReadStart is ReadStartSync for a caller with no way to throw: the stream's loop reports what
// onread threw.
func (s *snapshotStream) ReadStart() int {
	n, err := s.ReadStartSync()
	if err != nil {
		s.Loop.HandleError(err)
	}
	return n
}

// Write and Shutdown fail: node's HeapSnapshotStream is read-only, its DoWrite and DoShutdown
// unreachable from its JS.
func (s *snapshotStream) Write(js.Value, []byte) (int, error) { return notSupported(), nil }
func (s *snapshotStream) Shutdown(js.Value) (int, error)      { return notSupported(), nil }

func notSupported() int {
	n, _ := builtin.UVErrno("ENOTSUP")
	return n
}

// ReadStartSync emits the snapshot in 64 KiB chunks, then the end, as node's ReadStart serializes it.
func (s *snapshotStream) ReadStartSync() (int, error) {
	if s.done {
		return 0, nil
	}
	s.done = true
	for len(s.data) > 0 {
		n := min(len(s.data), 65536)
		chunk := s.data[:n]
		s.data = s.data[n:]
		if err := s.EmitRead(n, chunk); err != nil {
			return 0, err
		}
	}
	eof, _ := builtin.UVErrno("EOF")
	return 0, s.EmitRead(eof, nil)
}

// writeSnapshotFile writes a snapshot to path through the host, as node's WriteSnapshot opens it
// (owner read and write), throwing node's error for a failed open, write or close.
func writeSnapshotFile(r *js.Runtime, path string, numbers bool) error {
	st := nodehost.Of(r)
	abs, err := st.Abs(path)
	if err != nil {
		return builtin.UVException(r, err, "open", path, "")
	}
	f, err := st.Host.FS.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return builtin.UVException(r, err, "open", path, "")
	}
	if err := r.WriteHeapSnapshot(f, numbers); err != nil {
		f.Close()
		return builtin.UVException(r, err, "write", path, "")
	}
	if err := f.Close(); err != nil {
		return builtin.UVException(r, err, "close", path, "")
	}
	return nil
}

var diagnosticSeq atomic.Int32

// diagnosticFilename is node's DiagnosticFilename: prefix.YYYYMMDD.HHMMSS.pid.thread.seq.ext, the
// sequence counting every such name the process makes.
func diagnosticFilename(r *js.Runtime, prefix, ext string) string {
	now := time.Now()
	pid := nodehost.Of(r).Host.Proc.Getpid()
	return fmt.Sprintf("%s.%s.%d.0.%03d.%s", prefix, now.Format("20060102.150405"), pid, diagnosticSeq.Add(1), ext)
}
