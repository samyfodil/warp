// Package zlib is node's zlib module over the engine's port of zlib 1.3,
// so deflate, gzip and their raw forms make zlib's own bytes and report its errors.
package zlib

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"hash/crc32"
	"math"
	"sync"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

//go:embed zlibconstants.json
var constantsJSON []byte

func init() {
	builtin.RegisterInternal("zlib", load)
	builtin.CoreModule("zlib", "zlib")
	builtin.RegisterBinding("zlib", binding)
	builtin.RegisterConstants("zlib", constants)
}

type namedConstant struct {
	name  string
	value float64
}

var (
	constantsOnce sync.Once
	constantsList []namedConstant
	constantsMap  map[string]float64
)

// constantList is zlibconstants.json's entries, in node's order; Z_MAX_CHUNK, which JSON writes as
// null, is Infinity.
func constantList() []namedConstant {
	constantsOnce.Do(func() {
		dec := json.NewDecoder(bytes.NewReader(constantsJSON))
		if _, err := dec.Token(); err != nil {
			panic(err)
		}
		constantsMap = map[string]float64{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				panic(err)
			}
			var v *float64
			if err := dec.Decode(&v); err != nil {
				panic(err)
			}
			n := math.Inf(1)
			if v != nil {
				n = *v
			}
			constantsList = append(constantsList, namedConstant{k.(string), n})
			constantsMap[k.(string)] = n
		}
	})
	return constantsList
}

// constant is the zlib constant name.
func constant(name string) float64 {
	constantList()
	return constantsMap[name]
}

// constants is internalBinding('constants').zlib, node's, in node's order (zlibconstants.gen.js).
func constants(r *js.Runtime) (js.Value, error) {
	o, err := builtin.ConstantsObject(r)
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range constantList() {
		if err := builtin.DefineConstant(r, o, c.name, c.value); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func binding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	zlibCtor, err := streamClass(r, "Zlib", func(call js.FunctionCall) (context, error) {
		mode, err := call.Argument(0).ToInteger()
		if err != nil {
			return nil, err
		}
		return &zlibContext{mode: int(mode)}, nil
	}, initZlib, func(call js.FunctionCall) (js.Value, error) {
		d, _ := r.HostData(call.This)
		s, ok := d.(*stream)
		if !ok {
			return js.Value{}, nil
		}
		level, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		strategy, err := call.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		if e := s.ctx.(*zlibContext).setParams(int(level), int(strategy)); e != nil {
			return js.Value{}, s.emitError(e)
		}
		return js.Value{}, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("Zlib", zlibCtor); err != nil {
		return js.Value{}, err
	}
	for _, name := range []string{"BrotliEncoder", "BrotliDecoder"} {
		ctor, err := brotliClass(r, name)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(name, ctor); err != nil {
			return js.Value{}, err
		}
	}
	// crc32(data, value): data a string (its UTF-8) or an ArrayBufferView, value the CRC to go on from.
	err = goutil.SetMethod(r, o, "crc32", func(call js.FunctionCall) (js.Value, error) {
		var data []byte
		if d := call.Argument(0); d.IsString() {
			data = []byte(d.String())
		} else if b, ok := r.Bytes(d); ok {
			data = b
		}
		v, err := call.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(crc32.Update(uint32(v), crc32.IEEETable, data))
	})
	return o, err
}

// initZlib is init(windowBits, level, memLevel, strategy, writeResult, writeCallback, dictionary).
func initZlib(s *stream, call js.FunctionCall) (js.Value, error) {
	r := s.r
	if len(call.Arguments) == 5 {
		if d, err := nodehost.Of(r).Get(2); err == nil {
			d.File.Write([]byte("WARNING: You are likely using a version of node-tar or npm that " +
				"is incompatible with this version of Node.js.\nPlease use " +
				"either the version of npm that is bundled with Node.js, or " +
				"a version of npm (> 5.5.1 or < 5.4.0) or node-tar (> 4.0.1) " +
				"that is compatible with Node.js 9 and above.\n"))
		}
	}
	if len(call.Arguments) != 7 {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError",
			"init(windowBits, level, memLevel, strategy, writeResult, writeCallback, dictionary)"))
	}
	ints := make([]int, 4)
	for i := range ints {
		n, err := call.Argument(i).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		ints[i] = int(n)
	}
	if err := s.initStream(call.Argument(4), call.Argument(5)); err != nil {
		return js.Value{}, err
	}
	var dict []byte
	if b, ok := r.Bytes(call.Argument(6)); ok {
		dict = append([]byte(nil), b...)
	}
	s.ctx.(*zlibContext).init(ints[1], ints[0], ints[2], ints[3], dict)
	return js.Value{}, nil
}
