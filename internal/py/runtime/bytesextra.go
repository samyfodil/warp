package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The bytes and bytearray methods Objects/bytes_methods.c shares between them that str has a
// Unicode form of: ASCII case mapping, expandtabs, splitlines, zfill, removeprefix/suffix,
// maketrans; and their buffer and pickling methods (docs/56 §7.60).

func lazyInit9() {
	defBoth("capitalize", bytesCapitalizeFn, bytearrayCapitalizeFn)
	defBoth("title", bytesTitleFn, bytearrayTitleFn)
	defBoth("istitle", bytesIstitleFn, bytearrayIstitleFn)
	defBoth("isascii", bytesIsasciiFn, bytearrayIsasciiFn)
	defBoth("removeprefix", bytesRemoveprefixFn, bytearrayRemoveprefixFn)
	defBoth("removesuffix", bytesRemovesuffixFn, bytearrayRemovesuffixFn)
	defBoth("zfill", bytesZfillFn, bytearrayZfillFn)
	defBoth("expandtabs", bytesExpandtabsFn, bytearrayExpandtabsFn)
	defBoth("splitlines", bytesSplitlinesFn, bytearraySplitlinesFn)
	for _, t := range []int{tyBytes, tyBytearray} {
		defType(t, "maketrans", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("maketrans", args, 2, 2); err != nil {
				return Value{}, err
			}
			from, err := r.bytesArg(args[0])
			if err != nil {
				return Value{}, err
			}
			to, err := r.bytesArg(args[1])
			if err != nil {
				return Value{}, err
			}
			if len(from) != len(to) {
				return Value{}, raise("ValueError", "maketrans arguments must have same length")
			}
			table := make([]byte, 256)
			for i := range table {
				table[i] = byte(i)
			}
			for i := 0; i < len(from); i++ {
				table[from[i]] = to[i]
			}
			return r.newBytes(string(table))
		})
		defType(t, "__buffer__", func(r *Runtime, args []Value) (Value, error) {
			if err := bufferWrapperArgs(args); err != nil {
				return Value{}, err
			}
			flags, err := r.bufferFlags(args[1])
			if err != nil {
				return Value{}, err
			}
			return r.exporterView(args[0], flags)
		})
	}
	defType(tyBytes, "__bytes__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__bytes__", args, 1, 1); err != nil {
			return Value{}, err
		}
		if args[0].Kind == model.KBytes {
			return args[0], nil
		}
		return r.newBytes(r.bytesOf(r.unwrap(args[0])))
	})
	defType(tyBytes, "__getnewargs__", func(r *Runtime, args []Value) (Value, error) {
		b, err := r.newBytes(r.bytesOf(r.unwrap(args[0])))
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{b})
	})
	defType(tyBytearray, "__release_buffer__", func(r *Runtime, args []Value) (Value, error) { return r.releaseBuffer(args) })
	defType(tyBytearray, "__alloc__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__alloc__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return Int(int64(r.baAlloc(mem.Ref(r.unwrap(args[0]).Payload)))), nil
	})
	baInit := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		self := r.unwrap(args[0])
		fresh, err := r.callKw(typeValue(tyBytearray), args[1:], kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		return None, r.baStore(mem.Ref(self.Payload), r.bytesOf(fresh))
	}
	defType(tyBytearray, "__init__", func(r *Runtime, args []Value) (Value, error) { return baInit(r, args, nil, nil) })
	builtins[typeMethods[typeKey{tyBytearray, "__init__"}]].kw = baInit
	baReduce := func(r *Runtime, self Value, proto int64) (Value, error) {
		state := None
		if d, err := r.getAttrPlain(self, "__dict__"); err == nil {
			if n, _ := r.length(d); n > 0 {
				state = d
			}
		}
		s := r.bytesOf(r.unwrap(self))
		var args Value
		var err error
		if proto < 3 {
			var text, enc Value
			if text, err = r.newStr(latin1ToUTF8(s)); err != nil {
				return Value{}, err
			}
			if enc, err = r.newStr("latin-1"); err != nil {
				return Value{}, err
			}
			args, err = r.newTuple([]Value{text, enc})
		} else {
			var b Value
			if b, err = r.newBytes(s); err != nil {
				return Value{}, err
			}
			args, err = r.newTuple([]Value{b})
		}
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{r.classOf(self), args, state})
	}
	defType(tyBytearray, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__reduce__", args, 1, 1); err != nil {
			return Value{}, err
		}
		return baReduce(r, args[0], 0)
	})
	defType(tyBytearray, "__reduce_ex__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__reduce_ex__", args, 1, 2); err != nil {
			return Value{}, err
		}
		proto := 0
		if len(args) == 2 {
			var err error
			if proto, err = r.clinicInt(args[1]); err != nil {
				return Value{}, err
			}
		}
		return baReduce(r, args[0], int64(proto))
	})
}

// latin1ToUTF8 is s decoded as Latin-1.
func latin1ToUTF8(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteRune(rune(s[i]))
	}
	return b.String()
}

// baAlloc is a bytearray's allocated size, as ob_alloc counts it: its buffer's room and the
// trailing NUL CPython keeps.
func (r *Runtime) baAlloc(ref mem.Ref) int {
	d := r.baData(ref)
	if d == 0 {
		return 0
	}
	return int(r.m.ReadU32(d, value.ABMaxByteLenOff)) + 1
}

func init() { lazyInits = append(lazyInits, lazyInit9) }
