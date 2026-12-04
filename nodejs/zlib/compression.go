package zlib

import (
	"slices"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	nodestream "github.com/samyfodil/warp/nodejs/stream"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// The compression streams of node's internal/webstreams/compression: a zlib stream of the format's
// kind behind a readable and writable web stream pair.

// compressionFormats is the CompressionFormat enum, in the order of each kind's factories.
var compressionFormats = []string{"deflate", "deflate-raw", "gzip"}

type compressionKind struct {
	name      string
	factories [3]string
	// transform is the class's #transform: the pair.
	transform js.Private
}

var compressionKinds = []compressionKind{
	{"CompressionStream", [3]string{"createDeflate", "createDeflateRaw", "createGzip"},
		js.NewPrivate("CompressionStream.transform")},
	{"DecompressionStream", [3]string{"createInflate", "createInflateRaw", "createGunzip"},
		js.NewPrivate("DecompressionStream.transform")},
}

// pair is this.#transform, with V8's TypeError for an object the class did not make.
func (k *compressionKind) pair(r *js.Runtime, this js.Value) (js.Value, error) {
	if !this.HasPrivate(k.transform) {
		return js.Value{}, r.ThrowTypeError("Cannot read private member #transform from an object whose class did not declare it")
	}
	return this.GetPrivate(k.transform)
}

func (k *compressionKind) class(r *js.Runtime) (*webidl.Class, error) {
	c, err := webidl.NewScopedClass(r, k.name, 1, func(call js.FunctionCall) (any, error) {
		format, err := webidl.String(call.Argument(0))
		if err != nil {
			return nil, err
		}
		i := slices.Index(compressionFormats, format)
		if i < 0 {
			return nil, webidl.Coded(r, "TypeError", "ERR_INVALID_ARG_VALUE",
				"Failed to construct '%s': 1st argument value '%s' is not a valid enum value of type CompressionFormat.",
				k.name, format)
		}
		zlib, err := builtin.Require(r, "zlib")
		if err != nil {
			return nil, err
		}
		create, err := zlib.Get(k.factories[i])
		if err != nil {
			return nil, err
		}
		handle, err := create.Call(zlib)
		if err != nil {
			return nil, err
		}
		pair, err := nodestream.ReadableWritablePairFromDuplex(r, handle)
		if err != nil {
			return nil, err
		}
		return nil, call.This.SetPrivate(k.transform, pair)
	})
	if err != nil {
		return nil, err
	}
	for _, side := range []string{"readable", "writable"} {
		if err := c.Attribute(side, func(call js.FunctionCall) (js.Value, error) {
			pair, err := k.pair(r, call.This)
			if err != nil {
				return js.Value{}, err
			}
			return pair.Get(side)
		}, nil); err != nil {
			return nil, err
		}
	}
	return c, webidl.DefineInspect(r, c.Proto, webidl.InspectStream, func(this js.Value) (string, js.Value, error) {
		pair, err := k.pair(r, this)
		if err != nil {
			return "", js.Value{}, err
		}
		o, err := r.NewObject()
		if err != nil {
			return "", js.Value{}, err
		}
		for _, side := range []string{"readable", "writable"} {
			v, err := pair.Get(side)
			if err != nil {
				return "", js.Value{}, err
			}
			if err := o.Set(side, v); err != nil {
				return "", js.Value{}, err
			}
		}
		return k.name, o, nil
	})
}

func loadCompression(r *js.Runtime, module js.Value) error {
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for i := range compressionKinds {
		c, err := compressionKinds[i].class(r)
		if err != nil {
			return err
		}
		if err := exports.Set(c.Name, c.Ctor); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func init() {
	builtin.RegisterInternal("internal/webstreams/compression", loadCompression)
	for _, k := range compressionKinds {
		webstreams.RegisterExport(k.name, func(r *js.Runtime) (js.Value, error) {
			m, err := builtin.Require(r, "internal/webstreams/compression")
			if err != nil {
				return js.Value{}, err
			}
			return m.Get(k.name)
		})
	}
}
