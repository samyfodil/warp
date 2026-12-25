package builtin

import (
	"bytes"
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/dotenv"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	sd "github.com/samyfodil/warp/nodejs/internal/stringdecoder"
)

// The bindings node's C++ side gives the ported lib/*.js files, written in Go (and, where a binding
// is a few lines of JS in node too, as JS run from here).

func init() {
	RegisterBinding("util", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		priv, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, p := range privateSymbols {
			sym, err := PrivateSymbol(r, p[0])
			if err != nil {
				return js.Value{}, err
			}
			if err := priv.Set(p[0], sym); err != nil {
				return js.Value{}, err
			}
		}
		if err := o.Set("privateSymbols", priv); err != nil {
			return js.Value{}, err
		}
		fns := map[string]js.Func{
			"isInsideNodeModules": func(call js.FunctionCall) (js.Value, error) {
				limit, err := call.Argument(0).ToInteger()
				if err != nil {
					return js.Value{}, err
				}
				return r.ToValue(IsInsideNodeModules(r, int(limit), call.Argument(1).ToBoolean()))
			},
			// defineLazyProperties(target, id, keys, enumerable = true): node's DefineLazyProperties.
			"defineLazyProperties": func(call js.FunctionCall) (js.Value, error) {
				keys, err := arrayItems(call.Argument(2))
				if err != nil {
					return js.Value{}, err
				}
				enumerable := call.Argument(3).IsUndefined() || call.Argument(3).ToBoolean()
				return js.Value{}, DefineLazyProperties(r, call.Argument(0), call.Argument(1), keys, enumerable)
			},
			"getCallSites": func(call js.FunctionCall) (js.Value, error) {
				frames, err := call.Argument(0).ToInteger()
				if err != nil {
					return js.Value{}, err
				}
				return CallSites(r, int(frames))
			},
			"sleep": func(call js.FunctionCall) (js.Value, error) {
				ms, err := call.Argument(0).ToInteger()
				if err != nil {
					return js.Value{}, err
				}
				time.Sleep(time.Duration(ms) * time.Millisecond)
				return js.Value{}, nil
			},
		}
		constants, err := utilIntrospection(r, fns)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set("constants", constants); err != nil {
			return js.Value{}, err
		}
		// node_util.cc's order.
		if err := goutil.SetFuncs(r, o, fns, "isInsideNodeModules", "defineLazyProperties", "getPromiseDetails",
			"getProxyDetails", "previewEntries", "getOwnNonIndexProperties", "getConstructorName",
			"getExternalValue", "getCallSites", "sleep"); err != nil {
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
		// The Environment's should_abort_on_uncaught_toggle: 1, and 0 while a capture callback is set.
		u32, err := r.Get("Uint32Array")
		if err != nil {
			return js.Value{}, err
		}
		toggle, err := r.New(u32, r.Number(1))
		if err != nil {
			return js.Value{}, err
		}
		if err := toggle.SetIndex(0, r.Number(1)); err != nil {
			return js.Value{}, err
		}
		return o, o.Set("shouldAbortOnUncaughtToggle", toggle)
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
	RegisterInternal("internal/events/symbols", func(r *js.Runtime, module js.Value) error {
		exports, err := EventSymbols(r)
		if err != nil {
			return err
		}
		return module.Set("exports", exports)
	})
}

type eventSymbolsKey struct{}

// EventSymbols is internal/events/symbols's exports ({ kFirstEventParam }), made here so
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

// CallSites is the util binding's getCallSites(frames), node's GetCallSites: the frames of the
// current stack below the first (node:util's getCallSites), at most frames of them, each a
// null-prototype object of its function's name, its script's id (a string) and name, and its line
// and column.
func CallSites(r *js.Runtime, frames int) (js.Value, error) {
	stack := r.CurrentStack(frames + 1)
	if len(stack) > 0 {
		stack = stack[1:]
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	sites := make([]js.Value, len(stack))
	for i, f := range stack {
		o, err := r.NewObjectWithPrototype(null)
		if err != nil {
			return js.Value{}, err
		}
		for _, kv := range []struct {
			k string
			v any
		}{
			{"functionName", f.FunctionName}, {"scriptId", strconv.Itoa(f.ScriptID)}, {"scriptName", f.ScriptName},
			{"lineNumber", f.Line}, {"columnNumber", f.Column}, {"column", f.Column},
		} {
			if err := o.Set(kv.k, kv.v); err != nil {
				return js.Value{}, err
			}
		}
		sites[i] = o
	}
	return r.NewArray(sites...)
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
		{"kEncodingField", sd.EncodingField}, {"kNumFields", sd.NumFields}} {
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
	if err := o.Set("kSize", sd.Size); err != nil {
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
