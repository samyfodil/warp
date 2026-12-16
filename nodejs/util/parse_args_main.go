package util

import (
	"github.com/samyfodil/warp/js"
)

// throwNew is `throw new codes[code](args...)` at line and column of f.
func (m *parseArgsMod) throwNew(f *paFn, line, col int, code string, args ...js.Value) error {
	m.at(f, line, col)
	ctor, err := m.u.errorsExport("codes")
	if err != nil {
		return err
	}
	if ctor, err = ctor.Get(code); err != nil {
		return err
	}
	e, err := m.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return m.r.Throw(e)
}

// getMainArgs is process.argv without the executable and, unless -e/-p evaluates code, the script.
func (m *parseArgsMod) getMainArgs() (js.Value, error) {
	return m.run(m.mainArgs, 62, 28, func() (js.Value, error) {
		f := m.mainArgs
		execArgv, err := m.u.processGet("execArgv")
		if err != nil {
			return js.Value{}, err
		}
		skip := 2
		for i, flag := range [...]string{"-e", "--eval", "-p", "--print"} {
			m.at(f, 63+i, 7)
			has, err := m.prim("ArrayPrototypeIncludes", execArgv, m.str(flag))
			if err != nil {
				return js.Value{}, err
			}
			if has.ToBoolean() {
				skip = 1
				break
			}
		}
		line, col, callCol := 71, 38, 10
		if skip == 1 {
			line, col, callCol = 67, 40, 12
		}
		m.at(f, line, col)
		argv, err := m.u.processGet("argv")
		if err != nil {
			return js.Value{}, err
		}
		m.at(f, line, callCol)
		return m.prim("ArrayPrototypeSlice", argv, m.r.Number(float64(skip)))
	})
}

// paConfig is parseConfig of parseArgs.
type paConfig struct {
	options                         js.Value
	allowNegative, allowPositionals bool
}

func (m *parseArgsMod) checkOptionLikeValue(t *paToken) (js.Value, error) {
	return m.run(m.checkLike, 79, 29, func() (js.Value, error) {
		f := m.checkLike
		if t.inline.ToBoolean() {
			return js.Value{}, nil
		}
		like, err := m.isOptionLikeValue(t.value)
		if err != nil || !like.ToBoolean() {
			return js.Value{}, err
		}
		m.at(f, 81, 21)
		long, err := m.prim("StringPrototypeStartsWith", t.rawName, m.str("--"))
		if err != nil {
			return js.Value{}, err
		}
		line, col := 83, 43
		if long.ToBoolean() {
			line, col = 82, 17
		}
		m.at(f, line, col)
		raw, err := t.rawName.ToString()
		if err != nil {
			return js.Value{}, err
		}
		example := "'--" + t.name + "=-XYZ' or '" + raw + "-XYZ'"
		if long.ToBoolean() {
			example = "'" + raw + "=-XYZ'"
		}
		m.at(f, 84, 43)
		raw, err = t.rawName.ToString()
		if err != nil {
			return js.Value{}, err
		}
		m.at(f, 85, 60)
		raw2, err := t.rawName.ToString()
		if err != nil {
			return js.Value{}, err
		}
		msg := "Option '" + raw + "' argument is ambiguous.\nDid you forget to specify the option argument for '" + raw2 +
			"'?\nTo specify an option argument starting with a dash use " + example + "."
		return js.Value{}, m.throwNew(f, 87, 11, "ERR_PARSE_ARGS_INVALID_OPTION_VALUE", m.str(msg))
	})
}

func (m *parseArgsMod) checkOptionUsage(cfg *paConfig, t *paToken) (js.Value, error) {
	return m.run(m.checkUsage, 98, 8, func() (js.Value, error) {
		f := m.checkUsage
		name := m.str(t.name)
		tokenName := t.name
		unknown := func(line, col int) error {
			return m.throwNew(f, line, col, "ERR_PARSE_ARGS_UNKNOWN_OPTION", t.rawName, m.r.Bool(cfg.allowPositionals))
		}
		has, err := m.prim("ObjectPrototypeHasOwnProperty", cfg.options, name)
		if err != nil {
			return js.Value{}, err
		}
		if !has.ToBoolean() {
			neg := false
			if cfg.allowNegative {
				m.at(f, 100, 33)
				s, err := m.prim("StringPrototypeStartsWith", name, m.str("no-"))
				if err != nil {
					return js.Value{}, err
				}
				neg = s.ToBoolean()
			}
			if !neg {
				return js.Value{}, unknown(107, 13)
			}
			m.at(f, 101, 19)
			sl, err := m.prim("StringPrototypeSlice", name, m.r.Number(3))
			if err != nil {
				return js.Value{}, err
			}
			name, tokenName = sl, sl.String()
			m.at(f, 102, 12)
			has, err := m.prim("ObjectPrototypeHasOwnProperty", cfg.options, name)
			if err != nil {
				return js.Value{}, err
			}
			bad := !has.ToBoolean()
			if !bad {
				typ, err := m.optionType(f, 102, 55, cfg.options, name)
				if err != nil {
					return js.Value{}, err
				}
				bad = !isStr(typ, "boolean")
			}
			if bad {
				return js.Value{}, unknown(103, 15)
			}
		}
		m.at(f, 112, 17)
		short, err := m.optionsGetOwn(cfg.options, name, m.str("short"))
		if err != nil {
			return js.Value{}, err
		}
		shortAndLong := "--" + tokenName
		if short.ToBoolean() {
			m.at(f, 113, 39)
			s, err := short.ToString()
			if err != nil {
				return js.Value{}, err
			}
			shortAndLong = "-" + s + ", " + shortAndLong
		}
		typ, err := m.optionType(f, 114, 16, cfg.options, name)
		if err != nil {
			return js.Value{}, err
		}
		if isStr(typ, "string") && !t.value.IsString() {
			return js.Value{}, m.throwNew(f, 116, 11, "ERR_PARSE_ARGS_INVALID_OPTION_VALUE",
				m.str("Option '"+shortAndLong+" <value>' argument missing"))
		}
		if isStr(typ, "boolean") && !t.value.IsNullish() {
			return js.Value{}, m.throwNew(f, 120, 11, "ERR_PARSE_ARGS_INVALID_OPTION_VALUE",
				m.str("Option '"+shortAndLong+"' does not take an argument"))
		}
		return js.Value{}, nil
	})
}

func (m *parseArgsMod) storeOption(t *paToken, options, values js.Value, allowNegative bool) (js.Value, error) {
	return m.run(m.store, 135, 7, func() (js.Value, error) {
		f := m.store
		long := t.name
		if long == "__proto__" {
			return js.Value{}, nil
		}
		optionValue := t.value
		if allowNegative && optionValue.IsUndefined() {
			m.at(f, 139, 24)
			s, err := m.prim("StringPrototypeStartsWith", m.str(long), m.str("no-"))
			if err != nil {
				return js.Value{}, err
			}
			if s.ToBoolean() {
				m.at(f, 141, 18)
				sl, err := m.prim("StringPrototypeSlice", m.str(long), m.r.Number(3))
				if err != nil {
					return js.Value{}, err
				}
				long = sl.String()
				t.name = long
				if err := t.obj.SetValue("name", sl); err != nil {
					return js.Value{}, err
				}
				optionValue = m.r.Bool(false)
			}
		}
		newValue := optionValue
		if optionValue.IsNullish() {
			newValue = m.r.Bool(true)
		}
		key := m.str(long)
		m.at(f, 149, 7)
		multiple, err := m.optionsGetOwn(options, key, m.str("multiple"))
		if err != nil {
			return js.Value{}, err
		}
		if !multiple.ToBoolean() {
			return js.Value{}, values.SetKeyValue(key, newValue)
		}
		m.at(f, 155, 15)
		old, err := values.GetKey(key)
		if err != nil {
			return js.Value{}, err
		}
		if old.ToBoolean() {
			m.at(f, 156, 7)
			return m.prim("ArrayPrototypePush", old, newValue)
		}
		arr, err := m.r.NewArray(newValue)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, values.SetKeyValue(key, arr)
	})
}

// token is the JS object of t.
func (m *parseArgsMod) tokenObject(t *paToken) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return o, err
	}
	set := func(k string, v js.Value) {
		if err == nil {
			err = o.SetValue(k, v)
		}
	}
	set("kind", m.str(t.kind))
	if t.kind == "option" {
		set("name", m.str(t.name))
		set("rawName", t.rawName)
	}
	set("index", m.r.Number(float64(t.index)))
	if t.kind != "option-terminator" {
		set("value", t.value)
	}
	if t.kind == "option" {
		set("inlineValue", t.inline)
	}
	return o, err
}

func (m *parseArgsMod) lenNum(f *paFn, line, col int, v js.Value) (float64, error) {
	l, err := m.length(f, line, col, v)
	if err != nil {
		return 0, err
	}
	return l.ToNumber()
}

// argsToTokens is argsToTokens of parse_args.js: the Go tokens, where a nil one stands for an
// undefined element of the tokens array, and the tokens array.
func (m *parseArgsMod) argsToTokens(args, options js.Value) ([]*paToken, js.Value, error) {
	var tokens []*paToken
	tokenArr, err := m.r.NewArray()
	if err != nil {
		return nil, tokenArr, err
	}
	_, err = m.run(m.toTokens, 195, 25, func() (js.Value, error) {
		f := m.toTokens
		m.at(f, 195, 25)
		rem, err := m.prim("ArrayPrototypeSlice", args)
		if err != nil {
			return js.Value{}, err
		}
		index, group := -1, 0
		truthy := func(v js.Value, err error) (bool, error) { return v.ToBoolean(), err }
		longFor := func(line, col int, short js.Value) (js.Value, error) {
			m.at(f, line, col)
			return m.findLongOptionForShort(short, options)
		}
		push := func(arr js.Value, line, col int, v js.Value) error {
			m.at(f, line, col)
			_, err := m.prim("ArrayPrototypePush", arr, v)
			return err
		}
		addToken := func(line, col int, t *paToken) error {
			var err error
			if t.obj, err = m.tokenObject(t); err != nil {
				return err
			}
			if err := push(tokenArr, line, col, t.obj); err != nil {
				return err
			}
			tokens = append(tokens, t)
			return nil
		}
		shift := func(line, col int) (js.Value, error) {
			m.at(f, line, col)
			return m.prim("ArrayPrototypeShift", rem)
		}
		for {
			more, err := m.lengthCmp(f, 196, 24, 31, rem, 0, false)
			if err != nil {
				return js.Value{}, err
			}
			if !more {
				break
			}
			arg, err := shift(197, 17)
			if err != nil {
				return js.Value{}, err
			}
			m.at(f, 198, 34)
			next, err := rem.GetIndex(0)
			if err != nil {
				return js.Value{}, err
			}
			if group > 0 {
				group--
			} else {
				index++
			}
			if isStr(arg, "--") {
				if err := addToken(208, 7, &paToken{kind: "option-terminator", index: index}); err != nil {
					return js.Value{}, err
				}
				made := map[int]*paToken{}
				cb, err := m.arrow(paMainScript, 1, func(self *paFn, c js.FunctionCall) (js.Value, error) {
					return m.run(self, 211, 18, func() (js.Value, error) {
						idx, err := c.Argument(1).ToNumber()
						if err != nil {
							return js.Value{}, err
						}
						index++
						t := &paToken{kind: "positional", index: index, value: c.Argument(0)}
						if t.obj, err = m.tokenObject(t); err != nil {
							return js.Value{}, err
						}
						t.value, t.obj = t.value.Keep(), t.obj.Keep()
						made[int(idx)] = t
						return t.obj, nil
					})
				})
				if err != nil {
					return js.Value{}, err
				}
				m.at(f, 210, 17)
				mapped, err := m.prim("ArrayPrototypeMap", rem, cb.v)
				if err != nil {
					return js.Value{}, err
				}
				before, err := tokenArr.Length()
				if err != nil {
					return js.Value{}, err
				}
				m.at(f, 209, 7)
				if _, err := m.prim("ArrayPrototypePushApply", tokenArr, mapped); err != nil {
					return js.Value{}, err
				}
				after, err := tokenArr.Length()
				if err != nil {
					return js.Value{}, err
				}
				for i := int64(0); i < after-before; i++ {
					tokens = append(tokens, made[int(i)])
				}
				break
			}
			m.at(f, 217, 9)
			if ok, err := truthy(m.isLoneShortOption(arg)); err != nil {
				return js.Value{}, err
			} else if ok {
				short, err := m.charAt(f, 219, 27, arg, 1)
				if err != nil {
					return js.Value{}, err
				}
				long, err := longFor(220, 26, short)
				if err != nil {
					return js.Value{}, err
				}
				var value, inline js.Value
				typ, err := m.optionType(f, 223, 11, options, long)
				if err != nil {
					return js.Value{}, err
				}
				if isStr(typ, "string") && !next.IsNullish() {
					if value, err = shift(226, 17); err != nil {
						return js.Value{}, err
					}
					inline = m.r.Bool(false)
				}
				if err := addToken(229, 7, &paToken{kind: "option", name: long.String(), rawName: arg, index: index, value: value, inline: inline}); err != nil {
					return js.Value{}, err
				}
				if !value.IsNullish() {
					index++
				}
				continue
			}
			m.at(f, 237, 9)
			if ok, err := truthy(m.isShortOptionGroup(arg, options)); err != nil {
				return js.Value{}, err
			} else if ok {
				expanded, err := m.r.NewArray()
				if err != nil {
					return js.Value{}, err
				}
				count := 0
				for i := 1; ; i++ {
					above, err := m.lengthAbove(f, 240, 39, 33, arg, float64(i))
					if err != nil {
						return js.Value{}, err
					}
					if !above {
						break
					}
					short, err := m.charAt(f, 241, 29, arg, i)
					if err != nil {
						return js.Value{}, err
					}
					long, err := longFor(242, 28, short)
					if err != nil {
						return js.Value{}, err
					}
					typ, err := m.optionType(f, 243, 13, options, long)
					if err != nil {
						return js.Value{}, err
					}
					last := false
					if isStr(typ, "string") {
						if last, err = m.lengthIsLast(f, 244, 25, 32, arg, float64(i)); err != nil {
							return js.Value{}, err
						}
					}
					if !isStr(typ, "string") || last {
						if err := push(expanded, 246, 11, m.str("-"+short.String())); err != nil {
							return js.Value{}, err
						}
						count++
						continue
					}
					m.at(f, 250, 44)
					sl, err := m.prim("StringPrototypeSlice", arg, m.r.Number(float64(i)))
					if err != nil {
						return js.Value{}, err
					}
					if err := push(expanded, 250, 11, m.str("-"+sl.String())); err != nil {
						return js.Value{}, err
					}
					count++
					break
				}
				m.at(f, 254, 7)
				if _, err := m.prim("ArrayPrototypeUnshiftApply", rem, expanded); err != nil {
					return js.Value{}, err
				}
				group = count
				continue
			}
			m.at(f, 259, 9)
			if ok, err := truthy(m.isShortOptionAndValue(arg, options)); err != nil {
				return js.Value{}, err
			} else if ok {
				short, err := m.charAt(f, 261, 27, arg, 1)
				if err != nil {
					return js.Value{}, err
				}
				long, err := longFor(262, 26, short)
				if err != nil {
					return js.Value{}, err
				}
				m.at(f, 263, 21)
				value, err := m.prim("StringPrototypeSlice", arg, m.r.Number(2))
				if err != nil {
					return js.Value{}, err
				}
				if err := addToken(264, 7, &paToken{kind: "option", name: long.String(), rawName: m.str("-" + short.String()),
					index: index, value: value, inline: m.r.Bool(true)}); err != nil {
					return js.Value{}, err
				}
				continue
			}
			m.at(f, 271, 9)
			if ok, err := truthy(m.isLoneLongOption(arg)); err != nil {
				return js.Value{}, err
			} else if ok {
				m.at(f, 273, 26)
				long, err := m.prim("StringPrototypeSlice", arg, m.r.Number(2))
				if err != nil {
					return js.Value{}, err
				}
				var value, inline js.Value
				typ, err := m.optionType(f, 276, 11, options, long)
				if err != nil {
					return js.Value{}, err
				}
				if isStr(typ, "string") && !next.IsNullish() {
					if value, err = shift(279, 17); err != nil {
						return js.Value{}, err
					}
					inline = m.r.Bool(false)
				}
				if err := addToken(282, 7, &paToken{kind: "option", name: long.String(), rawName: arg, index: index, value: value, inline: inline}); err != nil {
					return js.Value{}, err
				}
				if !value.IsNullish() {
					index++
				}
				continue
			}
			m.at(f, 290, 9)
			if ok, err := truthy(m.isLongOptionAndValue(arg)); err != nil {
				return js.Value{}, err
			} else if ok {
				m.at(f, 292, 26)
				eq, err := m.prim("StringPrototypeIndexOf", arg, m.str("="))
				if err != nil {
					return js.Value{}, err
				}
				m.at(f, 293, 26)
				long, err := m.prim("StringPrototypeSlice", arg, m.r.Number(2), eq)
				if err != nil {
					return js.Value{}, err
				}
				x, err := eq.ToNumber()
				if err != nil {
					return js.Value{}, err
				}
				m.at(f, 294, 21)
				value, err := m.prim("StringPrototypeSlice", arg, m.r.Number(x+1))
				if err != nil {
					return js.Value{}, err
				}
				if err := addToken(295, 7, &paToken{kind: "option", name: long.String(), rawName: m.str("--" + long.String()),
					index: index, value: value, inline: m.r.Bool(true)}); err != nil {
					return js.Value{}, err
				}
				continue
			}
			if err := addToken(302, 5, &paToken{kind: "positional", index: index, value: arg}); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	})
	return tokens, tokenArr, err
}

// entries is ObjectEntries(options) and the call of ArrayPrototypeForEach with cb, at the lines and
// columns of parseArgs.
func (m *parseArgsMod) forEachEntry(options js.Value, entLine, entCol, callLine, callCol int, cb func(*paFn, js.Value, js.Value) error, line, col int) error {
	f := m.parse
	m.at(f, entLine, entCol)
	entries, err := m.prim("ObjectEntries", options)
	if err != nil {
		return err
	}
	fn, err := m.arrow(paMainScript, 1, func(self *paFn, c js.FunctionCall) (js.Value, error) {
		var key, cfg js.Value
		return m.run(self, line, col, func() (js.Value, error) {
			var err error
			if key, err = c.Argument(0).GetIndex(0); err != nil {
				return js.Value{}, err
			}
			if cfg, err = c.Argument(0).GetIndex(1); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, cb(self, key, cfg)
		})
	})
	if err != nil {
		return err
	}
	m.at(f, callLine, callCol)
	_, err = m.prim("ArrayPrototypeForEach", entries, fn.v)
	return err
}

func (m *parseArgsMod) parseArgs(config js.Value) (js.Value, error) {
	if config.IsUndefined() {
		config = m.kEmpty
	}
	return m.run(m.parse, 308, 16, func() (js.Value, error) {
		f := m.parse
		og := func(line, col int, key string) (js.Value, error) {
			m.at(f, line, col)
			return m.objectGetOwn(config, m.str(key))
		}
		def := func(v js.Value, err error, d js.Value) (js.Value, error) {
			if err != nil || !v.IsNullish() {
				return v, err
			}
			return d, nil
		}
		args, err := og(308, 16, "args")
		if err == nil && args.IsNullish() {
			m.at(f, 308, 48)
			args, err = m.getMainArgs()
		}
		if err != nil {
			return js.Value{}, err
		}
		strict, err := og(309, 18, "strict")
		if strict, err = def(strict, err, m.r.Bool(true)); err != nil {
			return js.Value{}, err
		}
		allowPositionals, err := og(310, 28, "allowPositionals")
		if allowPositionals, err = def(allowPositionals, err, m.r.Bool(!strict.ToBoolean())); err != nil {
			return js.Value{}, err
		}
		returnTokens, err := og(311, 24, "tokens")
		if returnTokens, err = def(returnTokens, err, m.r.Bool(false)); err != nil {
			return js.Value{}, err
		}
		allowNegative, err := og(312, 25, "allowNegative")
		if allowNegative, err = def(allowNegative, err, m.r.Bool(false)); err != nil {
			return js.Value{}, err
		}
		options, err := og(313, 19, "options")
		if err == nil && options.IsNullish() {
			options, err = m.r.NewObjectWithPrototype(m.u.null())
		}
		if err != nil {
			return js.Value{}, err
		}
		for _, v := range [...]struct {
			id        Validator
			line, col int
			value     js.Value
			name      string
		}{
			{ValidateArray, 318, 3, args, "args"},
			{ValidateBoolean, 319, 3, strict, "strict"},
			{ValidateBoolean, 320, 3, allowPositionals, "allowPositionals"},
			{ValidateBoolean, 321, 3, returnTokens, "tokens"},
			{ValidateBoolean, 322, 3, allowNegative, "allowNegative"},
			{ValidateObject, 323, 3, options, "options"},
		} {
			m.at(f, v.line, v.col)
			if _, err := Validate(m.r, v.id, v.value, m.str(v.name)); err != nil {
				return js.Value{}, err
			}
		}
		err = m.forEachEntry(options, 325, 5, 324, 3, func(self *paFn, key, cfg js.Value) error {
			return m.validateOption(self, key, cfg)
		}, 327, 7)
		if err != nil {
			return js.Value{}, err
		}
		m.at(f, 368, 18)
		toks, tokenArr, err := m.argsToTokens(args, options)
		if err != nil {
			return js.Value{}, err
		}
		values, err := m.r.NewObjectWithPrototype(m.u.null())
		if err != nil {
			return js.Value{}, err
		}
		positionals, err := m.r.NewArray()
		if err != nil {
			return js.Value{}, err
		}
		cfg := &paConfig{options: options, allowNegative: allowNegative.ToBoolean(), allowPositionals: allowPositionals.ToBoolean()}
		cb, err := m.arrow(paMainScript, 1, func(self *paFn, c js.FunctionCall) (js.Value, error) {
			idx, err := c.Argument(1).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			t := toks[int(idx)]
			return m.run(self, 379, 15, func() (js.Value, error) {
				if t == nil {
					return js.Value{}, m.r.ThrowTypeError("Cannot read properties of undefined (reading 'kind')")
				}
				switch t.kind {
				case "option":
					if strict.ToBoolean() {
						m.at(self, 381, 9)
						if _, err := m.checkOptionUsage(cfg, t); err != nil {
							return js.Value{}, err
						}
						m.at(self, 382, 9)
						if _, err := m.checkOptionLikeValue(t); err != nil {
							return js.Value{}, err
						}
					}
					m.at(self, 384, 7)
					return m.storeOption(t, options, values, cfg.allowNegative)
				case "positional":
					if !cfg.allowPositionals {
						return js.Value{}, m.throwNew(self, 387, 15, "ERR_PARSE_ARGS_UNEXPECTED_POSITIONAL", t.value)
					}
					m.at(self, 389, 7)
					return m.prim("ArrayPrototypePush", positionals, t.value)
				}
				return js.Value{}, nil
			})
		})
		if err != nil {
			return js.Value{}, err
		}
		m.at(f, 378, 3)
		if _, err := m.prim("ArrayPrototypeForEach", tokenArr, cb.v); err != nil {
			return js.Value{}, err
		}
		err = m.forEachEntry(options, 394, 25, 394, 3, func(self *paFn, key, optionConfig js.Value) error {
			m.at(self, 396, 28)
			must, err := m.useDefaultValueOption(key, optionConfig, values)
			if err != nil || !must.ToBoolean() {
				return err
			}
			m.at(self, 401, 26)
			d, err := m.objectGetOwn(optionConfig, m.str("default"))
			if err != nil || key.String() == "__proto__" {
				return err
			}
			return values.SetKeyValue(key, d)
		}, 396, 28)
		if err != nil {
			return js.Value{}, err
		}
		result, err := m.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := result.SetValue("values", values); err != nil {
			return js.Value{}, err
		}
		if err := result.SetValue("positionals", positionals); err != nil {
			return js.Value{}, err
		}
		if returnTokens.ToBoolean() {
			if err := result.SetValue("tokens", tokenArr); err != nil {
				return js.Value{}, err
			}
		}
		return result, nil
	})
}

// validateOption is the body of parseArgs' callback over the entries of options: one option's
// configuration checked.
func (m *parseArgsMod) validateOption(f *paFn, key, cfg js.Value) error {
	k := key.String()
	name := func(suffix string) js.Value { return m.str("options." + k + suffix) }
	check := func(line, col int, id Validator, v js.Value, n js.Value, extra ...js.Value) error {
		m.at(f, line, col)
		_, err := Validate(m.r, id, append([]js.Value{v, n}, extra...)...)
		return err
	}
	own := func(line, col int, prop string) (js.Value, error) {
		m.at(f, line, col)
		return m.objectGetOwn(cfg, m.str(prop))
	}
	hasOwn := func(line, col int, prop string) (bool, error) {
		m.at(f, line, col)
		h, err := m.prim("ObjectPrototypeHasOwnProperty", cfg, m.str(prop))
		return h.ToBoolean(), err
	}
	if err := check(327, 7, ValidateObject, cfg, name("")); err != nil {
		return err
	}
	typ, err := own(330, 26, "type")
	if err != nil {
		return err
	}
	types, err := m.r.NewArray(m.str("string"), m.str("boolean"))
	if err != nil {
		return err
	}
	if err := check(331, 7, ValidateUnion, typ, name(".type"), types); err != nil {
		return err
	}
	if has, err := hasOwn(333, 11, "short"); err != nil {
		return err
	} else if has {
		m.at(f, 334, 42)
		short, err := cfg.Get("short")
		if err != nil {
			return err
		}
		if err := check(335, 9, ValidateString, short, name(".short")); err != nil {
			return err
		}
		l, err := m.lenNum(f, 336, 25, short)
		if err != nil {
			return err
		}
		if l != 1 {
			return m.throwNew(f, 337, 17, "ERR_INVALID_ARG_VALUE", name(".short"), short, m.str("must be a single character"))
		}
	}
	multiple, err := own(345, 30, "multiple")
	if err != nil {
		return err
	}
	if has, err := hasOwn(346, 11, "multiple"); err != nil {
		return err
	} else if has {
		if err := check(347, 9, ValidateBoolean, multiple, name(".multiple")); err != nil {
			return err
		}
	}
	d, err := own(350, 28, "default")
	if err != nil || d.IsUndefined() {
		return err
	}
	id := ValidateString
	switch {
	case isStr(typ, "string") && multiple.ToBoolean():
		id = ValidateStringArray
	case isStr(typ, "boolean") && multiple.ToBoolean():
		id = ValidateBooleanArray
	case isStr(typ, "boolean"):
		id = ValidateBoolean
	}
	return check(362, 9, id, d, name(".default"))
}
