package builtin

import (
	"bytes"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/dotenv"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	sd "github.com/samyfodil/warp/nodejs/string_decoder"
)

// The bindings node's C++ side gives the ported lib/*.js files, written in Go (and, where a binding
// is a few lines of JS in node too, as JS run from here).

func init() {
	RegisterBinding("util", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := utilIntrospection(r, o); err != nil {
			return js.Value{}, err
		}
		s, err := get(r)
		if err != nil {
			return js.Value{}, err
		}
		// defineLazyProperties(target, id, keys, enumerable = true): node's DefineLazyProperties, a lazy
		// data property per key whose value is require(id)[key].
		err = goutil.SetFunc(r, o, "defineLazyProperties", func(call js.FunctionCall) (js.Value, error) {
			target, id := call.Argument(0), call.Argument(1)
			enumerable := call.Argument(3).IsUndefined() || call.Argument(3).ToBoolean()
			keys, err := arrayItems(call.Argument(2))
			if err != nil {
				return js.Value{}, err
			}
			for _, key := range keys {
				key := key
				err := target.SetLazyDataProperty(key, func() (js.Value, error) {
					mod, err := r.Call(s.require, js.Value{}, id)
					if err != nil {
						return js.Value{}, err
					}
					return mod.GetKey(key)
				}, enumerable)
				if err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		})
		if err != nil {
			return js.Value{}, err
		}
		// parseEnv(content) is node's ParseEnv: Dotenv::ParseContent's variables as an object.
		err = goutil.SetMethod(r, o, "parseEnv", func(call js.FunctionCall) (js.Value, error) {
			res, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			for _, e := range dotenv.Parse(call.Argument(0).String()) {
				if err := res.Set(e.Key, e.Value); err != nil {
					return js.Value{}, err
				}
			}
			return res, nil
		})
		if err != nil {
			return js.Value{}, err
		}
		priv, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for name := range privateSymbols {
			sym, err := PrivateSymbol(r, name)
			if err != nil {
				return js.Value{}, err
			}
			if err := priv.Set(name, sym); err != nil {
				return js.Value{}, err
			}
		}
		if err := o.Set("privateSymbols", priv); err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "guessHandleType", func(call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(guessHandleType(r, int(fd)))
		})
		if err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "isInsideNodeModules", func(call js.FunctionCall) (js.Value, error) {
			limit, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(IsInsideNodeModules(r, int(limit), call.Argument(1).ToBoolean()))
		})
		if err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "sleep", func(call js.FunctionCall) (js.Value, error) {
			ms, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			time.Sleep(time.Duration(ms) * time.Millisecond)
			return js.Value{}, nil
		})
		return o, err
	})

	// internalBinding('buffer'): the part of node's (src/node_buffer.cc) the ported modules call
	// directly, compare: two byte sequences ordered as memcmp orders them, -1, 0 or 1.
	RegisterBinding("buffer", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "compare", func(call js.FunctionCall) (js.Value, error) {
			a, ok1 := r.Bytes(call.Argument(0))
			b, ok2 := r.Bytes(call.Argument(1))
			if !ok1 || !ok2 {
				return js.Value{}, r.ThrowTypeError("compare: not a buffer")
			}
			return r.ToValue(bytes.Compare(a, b))
		})
		return o, err
	})
	RegisterBinding("string_decoder", stringDecoderBinding)
	RegisterBinding("event_symbols", EventSymbols)

	// internalBinding('tty_wrap'): the terminal queries tty.js makes of an fd.
	RegisterBinding("tty_wrap", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "isTTY", func(call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(isTerminal(r, int(fd)))
		})
		if err != nil {
			return js.Value{}, err
		}
		// getWindowSize(fd, [cols, rows]) fills the array and returns 0, or returns the error code.
		err = goutil.SetFunc(r, o, "getWindowSize", func(call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			cols, rows, err := windowSize(r, int(fd))
			if err != nil {
				return r.ToValue(errCode(err))
			}
			size := call.Argument(1)
			if err := size.Set("0", cols); err != nil {
				return js.Value{}, err
			}
			if err := size.Set("1", rows); err != nil {
				return js.Value{}, err
			}
			return r.ToValue(0)
		})
		if err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "setRawMode", func(call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if err := setRawMode(r, int(fd), call.Argument(1).ToBoolean()); err != nil {
				return r.ToValue(errCode(err))
			}
			return r.ToValue(0)
		})
		return o, err
	})
}

type eventSymbolsKey struct{}

// EventSymbols is lib/internal/events/symbols.js's exports ({ kFirstEventParam }), made here so
// that the events module (nodejs/events, which the loader itself may need before it can run a
// module) shares the symbol without loading one.
func EventSymbols(r *js.Runtime) (js.Value, error) {
	if v, ok := r.Data(eventSymbolsKey{}).(js.Value); ok {
		return v, nil
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	sym, err := r.NewSymbol("kFirstEventParam")
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("kFirstEventParam", sym); err != nil {
		return js.Value{}, err
	}
	r.SetData(eventSymbolsKey{}, o)
	return o, nil
}

// Handle types, as node's util binding numbers them for guessHandleType.
const (
	handleTCP = iota
	handleTTY
	handleUDP
	handleFile
	handlePipe
	handleUnknown
)

// IsInsideNodeModules is the util binding's isInsideNodeModules(frameLimit, defaultValue): whether a
// frame of the current stack, not node's own, is a script under node_modules; def when the stack
// reaches the limit.
func IsInsideNodeModules(r *js.Runtime, limit int, def bool) bool {
	frames := r.CurrentStack(limit)
	if len(frames) == limit {
		return def
	}
	for _, f := range frames {
		n := f.ScriptName
		if n == "" || strings.HasPrefix(n, "node:") {
			continue
		}
		if strings.Contains(n, "/node_modules/") || strings.Contains(n, "\\node_modules\\") ||
			strings.Contains(n, "/node_modules\\") || strings.Contains(n, "\\node_modules/") {
			return true
		}
	}
	return false
}

// ── string_decoder (src/string_decoder.cc) ────────────────────────────────────────────────────────

// stringDecoderBinding is the decoder over a state Buffer JS allocates (nodejs/string_decoder).
func stringDecoderBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		name string
		v    int
	}{{"kIncompleteCharactersStart", sd.IncompleteStart}, {"kIncompleteCharactersEnd", sd.IncompleteEnd},
		{"kMissingBytes", sd.MissingBytes}, {"kBufferedBytes", sd.BufferedBytes},
		{"kEncodingField", sd.EncodingField}, {"kNumFields", sd.NumFields}, {"kSize", sd.Size}} {
		if err := o.Set(c.name, c.v); err != nil {
			return js.Value{}, err
		}
	}
	names := make([]js.Value, len(nodeutil.Encodings))
	for i, n := range nodeutil.Encodings {
		if names[i], err = r.ToValue(n); err != nil {
			return js.Value{}, err
		}
	}
	encodings, err := r.NewArray(names...)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("encodings", encodings); err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "decode", func(call js.FunctionCall) (js.Value, error) {
		return sd.DecodeBuffer(r, call.Argument(0), call.Argument(1))
	})
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "flush", func(call js.FunctionCall) (js.Value, error) {
		return sd.FlushBuffer(r, call.Argument(0))
	})
	return o, err
}
