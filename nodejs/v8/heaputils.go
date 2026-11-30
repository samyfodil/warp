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
	// triggerHeapSnapshot writes a snapshot to filename, or to a diagnostic file name in the working
	// directory, and returns the name.
	err = goutil.SetFunc(r, o, "triggerHeapSnapshot", func(call js.FunctionCall) (js.Value, error) {
		name := call.Argument(0)
		path := ""
		if name.IsUndefined() {
			path = diagnosticFilename(r, "Heap", "heapsnapshot")
		} else {
			path = name.String()
		}
		if err := writeSnapshotFile(r, path, numericValues(r, call.Argument(1))); err != nil {
			return js.Value{}, err
		}
		if name.IsUndefined() {
			return r.ToValue(path)
		}
		return name, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.SetFunc(r, proto, "readStart", func(call js.FunctionCall) (js.Value, error) {
		d, _ := r.HostData(call.This)
		s, ok := d.(*snapshotStream)
		if !ok {
			return js.Value{}, nil
		}
		if err := s.emit(); err != nil {
			return js.Value{}, err
		}
		return r.ToValue(0)
	}); err != nil {
		return js.Value{}, err
	}
	if err := goutil.SetFunc(r, proto, "readStop", func(call js.FunctionCall) (js.Value, error) {
		return r.ToValue(0)
	}); err != nil {
		return js.Value{}, err
	}
	// createHeapSnapshotStream takes a snapshot now; the stream's readStart hands it over.
	err = goutil.SetFunc(r, o, "createHeapSnapshotStream", func(call js.FunctionCall) (js.Value, error) {
		var buf bytes.Buffer
		if err := r.WriteHeapSnapshot(&buf, numericValues(r, call.Argument(0))); err != nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", err.Error()))
		}
		loop := eventloop.Get(r)
		if loop == nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", "a heap snapshot stream needs an event loop"))
		}
		s := &snapshotStream{data: buf.Bytes()}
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
	})
	return o, err
}

// snapshotStream is node's HeapSnapshotStream: readStart emits the snapshot in 64 KiB chunks, then
// the end.
type snapshotStream struct {
	streambase.Common
	data []byte
	done bool
}

func (s *snapshotStream) emit() error {
	if s.done {
		return nil
	}
	s.done = true
	for len(s.data) > 0 {
		n := min(len(s.data), 65536)
		chunk := s.data[:n]
		s.data = s.data[n:]
		if err := s.EmitRead(n, chunk); err != nil {
			return err
		}
	}
	eof, _ := builtin.UVErrno("EOF")
	return s.EmitRead(eof, nil)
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
