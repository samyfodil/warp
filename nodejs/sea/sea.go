// Package sea is node's lib/sea.js, the assets a single-executable application carries, over
// internalBinding('sea'). A warp process is never one (warp build makes an archive that warp runs,
// not an executable with a blob injected), so isSea is false and each getter throws
// ERR_NOT_IN_SINGLE_EXECUTABLE_APPLICATION, as in a node process that is not one.
package sea

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() {
	builtin.RegisterBinding("sea", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		no := func(js.FunctionCall) (js.Value, error) { return r.Bool(false), nil }
		// getAsset is reached only in an application, where it answers the asset of a key.
		none := func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }
		fns := map[string]js.Func{"isSea": no, "isExperimentalSeaWarningNeeded": no, "getAsset": none}
		return o, goutil.SetFuncs(r, o, fns, "isSea", "isExperimentalSeaWarningNeeded", "getAsset")
	})
	builtin.RegisterInternal("sea", load)
}

type sea struct {
	r                                   *js.Runtime
	l                                   *goutil.Lib
	f                                   *goutil.Frames
	isSea, getAssetInternal             js.Value
	textDecoder, blob, slice            js.Value
	getAsset, getRawAsset, getAssetBlob js.Value
}

func load(r *js.Runtime, module js.Value) error {
	s := &sea{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:sea")}
	err := builtin.Take(r, s.l,
		builtin.Prim(&s.slice, "ArrayBufferPrototypeSlice"),
		builtin.Bind("sea", &s.isSea, "isSea"), builtin.Bind("sea", &s.getAssetInternal, "getAsset"),
		builtin.Imp("internal/encoding", &s.textDecoder, "TextDecoder"), builtin.Imp("internal/validators", nil),
		builtin.Imp("internal/errors", nil), builtin.Imp("internal/blob", &s.blob, "Blob"),
	)
	if err != nil {
		return err
	}
	err = s.l.Functions(
		goutil.Declare(&s.getRawAsset, "getRawAsset", 1, func(c js.FunctionCall) (js.Value, error) {
			return s.rawAsset(c.This, c.Argument(0))
		}),
		goutil.Declare(&s.getAsset, "getAsset", 2, s.getAssetCall),
		goutil.Declare(&s.getAssetBlob, "getAssetAsBlob", 2, s.getAssetAsBlobCall),
	)
	if err != nil {
		return err
	}
	exports, err := s.l.Scope("isSea", s.isSea, "getAsset", s.getAsset, "getRawAsset", s.getRawAsset,
		"getAssetAsBlob", s.getAssetBlob)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// rawAsset is getRawAsset(key) called on this: the asset of key, an ArrayBuffer.
func (s *sea) rawAsset(this, key js.Value) (js.Value, error) {
	return s.l.In(s.f, "getRawAsset", 24, 3, this, s.getRawAsset, func(x *goutil.Run) js.Value {
		x.Do(24, 3, func() (js.Value, error) { return js.Value{}, nerrors.ValidateString(s.r, key, "key") })
		if !x.Call(26, 8, s.isSea, js.Value{}, "isSea").ToBoolean() {
			x.Do(27, 11, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(s.r, "", "ERR_NOT_IN_SINGLE_EXECUTABLE_APPLICATION")
			})
			return js.Value{}
		}
		asset := x.Call(30, 17, s.getAssetInternal, js.Value{}, "getAssetInternal", key)
		if x.Err == nil && asset.IsUndefined() {
			x.Do(32, 11, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(s.r, "", "ERR_SINGLE_EXECUTABLE_APPLICATION_ASSET_NOT_FOUND", key)
			})
		}
		return asset
	})
}

// getAssetCall is getAsset(key, encoding): a copy of the asset, or it decoded from encoding.
func (s *sea) getAssetCall(c js.FunctionCall) (js.Value, error) {
	key, encoding := c.Argument(0), c.Argument(1)
	return s.l.In(s.f, "getAsset", 47, 3, c.This, s.getAsset, func(x *goutil.Run) js.Value {
		if !encoding.IsUndefined() {
			x.Do(48, 5, func() (js.Value, error) { return js.Value{}, nerrors.ValidateString(s.r, encoding, "encoding") })
		}
		asset := x.Do(50, 17, func() (js.Value, error) { return s.rawAsset(js.Value{}, key) })
		if x.Err != nil {
			return js.Value{}
		}
		if encoding.IsUndefined() {
			return x.Call(52, 12, s.slice, js.Value{}, "ArrayBufferPrototypeSlice", asset)
		}
		decoder := x.Construct(54, 19, s.textDecoder, encoding)
		return x.Invoke(55, 18, decoder, "decode", "decoder.decode", asset)
	})
}

// getAssetAsBlobCall is getAssetAsBlob(key, options): the asset in a Blob.
func (s *sea) getAssetAsBlobCall(c js.FunctionCall) (js.Value, error) {
	key, options := c.Argument(0), c.Argument(1)
	return s.l.In(s.f, "getAssetAsBlob", 67, 17, c.This, s.getAssetBlob, func(x *goutil.Run) js.Value {
		asset := x.Do(67, 17, func() (js.Value, error) { return s.rawAsset(js.Value{}, key) })
		if x.Err != nil {
			return js.Value{}
		}
		return x.Construct(68, 10, s.blob, x.Array(asset), options)
	})
}
