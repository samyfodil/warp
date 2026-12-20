package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node's lib/_stream_duplex.js, _stream_passthrough.js, _stream_readable.js, _stream_transform.js
// and _stream_writable.js keep a stream class under the module name it had before stream; its
// _stream_wrap.js is internal/js_stream_socket, with a deprecation warning when first loaded.
func init() {
	for id, class := range map[string]string{"_stream_duplex": "Duplex", "_stream_passthrough": "PassThrough",
		"_stream_readable": "Readable", "_stream_transform": "Transform", "_stream_writable": "Writable"} {
		builtin.RegisterInternal(id, func(r *js.Runtime, module js.Value) error {
			f := goutil.NewFrames(r, "node:"+id)
			return f.In("", 5, 18, func() error {
				stream, err := builtin.Require(r, "stream")
				if err != nil {
					return err
				}
				c, err := goutil.NewLib(r).Get(stream, class)
				if err != nil {
					return err
				}
				return module.Set("exports", c)
			})
		})
		builtin.CoreModule(id, id)
	}
	builtin.RegisterInternal("_stream_wrap", func(r *js.Runtime, module js.Value) error {
		f := goutil.NewFrames(r, "node:_stream_wrap")
		l := goutil.NewLib(r)
		return f.In("", 3, 18, func() error {
			socket, err := builtin.Require(r, "internal/js_stream_socket")
			if err != nil {
				return err
			}
			if err := module.Set("exports", socket); err != nil {
				return err
			}
			f.At("", 4, 9)
			proc, err := r.Get("process")
			if err != nil {
				return err
			}
			_, err = l.Invoke(proc, "emitWarning", "process.emitWarning", l.Key("The _stream_wrap module is deprecated."),
				l.Key("DeprecationWarning"), l.Key("DEP0125"))
			return err
		})
	})
	builtin.CoreModule("_stream_wrap", "_stream_wrap")
}
