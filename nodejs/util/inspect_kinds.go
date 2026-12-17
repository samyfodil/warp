package util

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const (
	kWeak = iota
	kIterator
	kMapEntries
)

// clampLen is MathMin(MathMax(0, ctx.maxArrayLength), length), the builtins called where an
// operand is no number.
func (m *inspectMod) clampLen(ctx *inspectCtx, length js.Value, fn string, line, maxCol, minCol int) (float64, error) {
	mal := ctx.opt[optMaxArrayLength]
	a, ok := num(mal)
	x := m.r.Number(jsMax(0, a))
	if !ok {
		m.at(fn, line, maxCol)
		var err error
		if x, err = m.u.callPrimordial("MathMax", m.r.Number(0), mal); err != nil {
			return 0, err
		}
	}
	if b, ok := num(length); ok {
		f, _ := x.ToNumber()
		return jsMin(f, b), nil
	}
	m.at(fn, line, minCol)
	y, err := m.u.callPrimordial("MathMin", x, length)
	if err != nil {
		return 0, err
	}
	f, _ := y.ToNumber()
	return f, nil
}

// maxOf0 is MathMax(ctx.maxArrayLength, 0).
func (m *inspectMod) maxOf0(ctx *inspectCtx, fn string, line, col int) (float64, error) {
	mal := ctx.opt[optMaxArrayLength]
	if a, ok := num(mal); ok {
		return jsMax(a, 0), nil
	}
	m.at(fn, line, col)
	x, err := m.u.callPrimordial("MathMax", mal, m.r.Number(0))
	if err != nil {
		return 0, err
	}
	f, _ := x.ToNumber()
	return f, nil
}

// arrayLength is `new Array(n)`'s check of n: V8's RangeError for no valid array length.
func (m *inspectMod) arrayLength(n float64, fn string, line, col int) (int, error) {
	if n != math.Trunc(n) || n < 0 || n > math.MaxUint32 {
		m.at(fn, line, col)
		e, err := m.r.NewError("RangeError", "Invalid array length")
		if err != nil {
			return 0, err
		}
		return 0, m.r.Throw(e)
	}
	return int(n), nil
}

// sub is a - b for a length a and an option or property b.
func (m *inspectMod) sub(a, b js.Value, fn string, line, col int) (float64, error) {
	x, xok := num(a)
	y, yok := num(b)
	if xok && yok {
		return x - y, nil
	}
	m.at(fn, line, col)
	d, err := goutil.Sub(m.r, a, b)
	if err != nil {
		return 0, err
	}
	f, _ := d.ToNumber()
	return f, nil
}

// formatArray is node's formatArray(ctx, value, recurseTimes).
func (m *inspectMod) formatArray(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatArray", 1805, 24, func() error {
		const fn = "formatArray"
		valLen, err := value.Get("length")
		if err != nil {
			return err
		}
		n, err := m.clampLen(ctx, valLen, fn, 1806, 23, 15)
		if err != nil {
			return err
		}
		remaining, err := m.sub(valLen, m.r.Number(n), fn, 1808, 29)
		if err != nil {
			return err
		}
		out = []string{}
		for i := 0; float64(i) < n; i++ {
			key := m.r.Number(float64(i))
			m.at(fn, 1812, 10)
			own, err := m.hasOwn(value, key)
			if err != nil {
				return err
			}
			if !own {
				m.at(fn, 1813, 14)
				out, err = m.formatSpecialArray(ctx, value, recurseTimes, n, out, i)
				return err
			}
			m.at(fn, 1815, 32)
			s, err := m.formatProperty(ctx, value, recurseTimes, key, kArrayType, nil, value)
			if err != nil {
				return err
			}
			out = append(out, s)
		}
		if remaining > 0 {
			out = append(out, m.remainingText(remaining))
		}
		return nil
	})
	return out, err
}

var numberRegExp = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

// formatSpecialArray is node's formatSpecialArray: an array with holes, from index i on.
func (m *inspectMod) formatSpecialArray(ctx *inspectCtx, value js.Value, recurseTimes, maxLength float64, output []string, i int) ([]string, error) {
	err := m.in("formatSpecialArray", 1746, 16, func() error {
		const fn = "formatSpecialArray"
		var keys []js.Value
		var err error
		if m.r.IsProxy(value) {
			kv, err := m.u.callPrimordial("ObjectKeys", value)
			if err != nil {
				return err
			}
			if keys, err = m.r.Iterate(kv); err != nil {
				return err
			}
		} else if keys, err = value.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, false); err != nil {
			return err
		}
		index := float64(i)
		for ; i < len(keys) && float64(len(output)) < maxLength; i++ {
			key := keys[i].String()
			tmp := math.NaN()
			if f, err := strconv.ParseFloat(key, 64); err == nil {
				tmp = f
			}
			if tmp > math.MaxUint32-1 {
				break
			}
			if m.fmtNum(index) != key {
				if !numberRegExp.MatchString(key) {
					break
				}
				emptyItems := tmp - index
				message := "<" + m.fmtNum(emptyItems) + " empty item"
				if emptyItems > 1 {
					message += "s"
				}
				m.at(fn, 1762, 38)
				s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", message+">", "undefined")
				if err != nil {
					return err
				}
				output = append(output, s)
				index = tmp
				if float64(len(output)) == maxLength {
					break
				}
			}
			m.at(fn, 1768, 32)
			s, err := m.formatProperty(ctx, value, recurseTimes, keys[i], kArrayType, nil, value)
			if err != nil {
				return err
			}
			output = append(output, s)
			index++
		}
		m.at(fn, 1771, 27)
		length, err := value.Get("length")
		if err != nil {
			return err
		}
		remaining, err := m.sub(length, m.r.Number(index), fn, 1771, 34)
		if err != nil {
			return err
		}
		if float64(len(output)) != maxLength {
			if remaining > 0 {
				message := "<" + m.fmtNum(remaining) + " empty item"
				if remaining > 1 {
					message += "s"
				}
				m.at(fn, 1776, 38)
				s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", message+">", "undefined")
				if err != nil {
					return err
				}
				output = append(output, s)
			}
		} else if remaining > 0 {
			output = append(output, m.remainingText(remaining))
		}
		return nil
	})
	return output, err
}

// formatArrayBuffer is node's formatArrayBuffer(ctx, value): its bytes in hex.
func (m *inspectMod) formatArrayBuffer(ctx *inspectCtx, value js.Value, _ float64) ([]string, error) {
	var out []string
	err := m.in("formatArrayBuffer", 1787, 14, func() error {
		const fn = "formatArrayBuffer"
		r := m.r
		if r.WasDetached(value) {
			m.at(fn, 1789, 17)
			s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", "(detached)", "special")
			out = []string{s}
			return err
		}
		u8, err := m.u.primordial("Uint8Array")
		if err != nil {
			return err
		}
		buffer, err := r.New(u8, value)
		if err != nil {
			return err
		}
		if m.hexSlice.IsUndefined() {
			b, err := builtin.Require(r, "buffer")
			if err != nil {
				return err
			}
			bc, err := b.Get("Buffer")
			if err != nil {
				return err
			}
			proto, err := bc.Get("prototype")
			if err != nil {
				return err
			}
			hs, err := proto.Get("hexSlice")
			if err != nil {
				return err
			}
			m.hexSlice = hs.Keep()
		}
		n, err := buffer.Length()
		if err != nil {
			return err
		}
		length := r.Number(float64(n))
		mal := ctx.opt[optMaxArrayLength]
		end := length
		if f, ok := num(mal); ok {
			end = r.Number(jsMin(f, float64(n)))
		} else {
			m.at(fn, 1795, 25)
			if end, err = m.u.callPrimordial("MathMin", mal, length); err != nil {
				return err
			}
		}
		m.at(fn, 1795, 5)
		hex, err := r.Call(m.hexSlice, buffer, r.Number(0), end)
		if err != nil {
			return err
		}
		h := hex.String()
		var b strings.Builder
		for i := 0; i+1 < len(h); i += 2 {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(h[i : i+2])
		}
		str := b.String()
		remaining, err := m.sub(length, mal, fn, 1798, 35)
		if err != nil {
			return err
		}
		if remaining > 0 {
			str += " ... " + m.fmtNum(remaining) + " more byte"
			if remaining > 1 {
				str += "s"
			}
		}
		m.at(fn, 1801, 18)
		s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", "[Uint8Contents]", "special")
		out = []string{s + ": <" + str + ">"}
		return err
	})
	return out, err
}

// formatTypedArray is node's formatTypedArray(value, length, ctx, ignored, recurseTimes).
func (m *inspectMod) formatTypedArray(value js.Value, length float64, ctx *inspectCtx, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatTypedArray", 1824, 29, func() error {
		const fn = "formatTypedArray"
		maxLength, err := m.clampLen(ctx, m.r.Number(length), fn, 1824, 29, 21)
		if err != nil {
			return err
		}
		m.at(fn, 1825, 27)
		vl, err := value.Get("length")
		if err != nil {
			return err
		}
		remaining, err := m.sub(vl, m.r.Number(maxLength), fn, 1825, 34)
		if err != nil {
			return err
		}
		n, err := m.arrayLength(maxLength, fn, 1826, 18)
		if err != nil {
			return err
		}
		out = make([]string, n, n+6)
		m.at(fn, 1827, 34)
		vl, err = value.Get("length")
		if err != nil {
			return err
		}
		positive, err := m.greaterThan(vl, 0, fn, 1827, 41)
		if err != nil {
			return err
		}
		bigints := true
		if positive {
			first, err := value.GetIndex(0)
			if err != nil {
				return err
			}
			bigints = !first.IsNumber()
		}
		sep := ctx.opt[optNumericSeparator].ToBoolean()
		for i := range n {
			x, err := value.GetIndex(int64(i))
			if err != nil {
				return err
			}
			m.at(fn, 1831, 17)
			if bigints {
				out[i], err = m.formatBigInt(ctx.stylize, "fn", ctx, x, sep)
			} else {
				out[i], err = m.formatNumber(ctx, ctx.stylize, "fn", x, sep)
			}
			if err != nil {
				return err
			}
		}
		if remaining > 0 {
			out = append(out, m.remainingText(remaining))
		}
		if ctx.opt[optShowHidden].ToBoolean() {
			ctx.indentationLvl += 2
			for _, key := range [...]string{"BYTES_PER_ELEMENT", "length", "byteLength", "byteOffset", "buffer"} {
				m.at(fn, 1847, 41)
				v, err := value.Get(key)
				if err != nil {
					return err
				}
				m.at(fn, 1847, 19)
				str, err := m.formatValue(ctx, v, recurseTimes, true)
				if err != nil {
					return err
				}
				out = append(out, "["+key+"]: "+str)
			}
			ctx.indentationLvl -= 2
		}
		return nil
	})
	return out, err
}

// greaterThan is `v > n` for a property v.
func (m *inspectMod) greaterThan(v js.Value, n float64, fn string, line, col int) (bool, error) {
	if f, ok := num(v); ok {
		return f > n, nil
	}
	m.at(fn, line, col)
	return m.r.GreaterThan(v, m.r.Number(n))
}

// formatSet is node's formatSet(value, ctx, ignored, recurseTimes) of a Set, or of the iterator of
// one with no prototype.
func (m *inspectMod) formatSet(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatSet", 1856, 24, func() error {
		const fn = "formatSet"
		length, err := value.Get("size")
		if err != nil {
			return err
		}
		maxLength, err := m.clampLen(ctx, length, fn, 1857, 29, 21)
		if err != nil {
			return err
		}
		remaining, err := m.sub(length, m.r.Number(maxLength), fn, 1858, 28)
		if err != nil {
			return err
		}
		out = []string{}
		ctx.indentationLvl += 2
		i := 0
		at := js.ForOfSites{Iterator: m.site(fn, 1862, 19), Next: m.site(fn, 1862, 14), Close: m.site(fn, 1862, 3)}
		err = m.r.ForOfAt(value, at, func(v js.Value) error {
			if float64(i) >= maxLength {
				return js.BreakLoop
			}
			m.at(fn, 1864, 32)
			s, err := m.formatValue(ctx, v, recurseTimes, false)
			if err != nil {
				return err
			}
			out = append(out, s)
			i++
			return nil
		})
		if err != nil {
			return err
		}
		if remaining > 0 {
			out = append(out, m.remainingText(remaining))
		}
		ctx.indentationLvl -= 2
		return nil
	})
	return out, err
}

// formatMap is node's formatMap(value, ctx, ignored, recurseTimes) of a Map, or of the entries
// iterator of one with no prototype.
func (m *inspectMod) formatMap(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatMap", 1875, 24, func() error {
		const fn = "formatMap"
		r := m.r
		length, err := value.Get("size")
		if err != nil {
			return err
		}
		maxLength, err := m.clampLen(ctx, length, fn, 1876, 29, 21)
		if err != nil {
			return err
		}
		remaining, err := m.sub(length, r.Number(maxLength), fn, 1877, 28)
		if err != nil {
			return err
		}
		out = []string{}
		ctx.indentationLvl += 2
		i := 0
		at := js.ForOfSites{Iterator: m.site(fn, 1881, 32), Next: m.site(fn, 1881, 14), Close: m.site(fn, 1881, 3)}
		err = r.ForOfAt(value, at, func(entry js.Value) error {
			m.at(fn, 1881, 19)
			k, err := goutil.Destructure(r, entry, "0", ".for")
			if err != nil {
				return err
			}
			m.at(fn, 1881, 25)
			v, err := goutil.Destructure(r, entry, "1", ".for")
			if err != nil {
				return err
			}
			if float64(i) >= maxLength {
				return js.BreakLoop
			}
			m.at(fn, 1885, 10)
			ks, err := m.formatValue(ctx, k, recurseTimes, false)
			if err != nil {
				return err
			}
			m.at(fn, 1885, 50)
			vs, err := m.formatValue(ctx, v, recurseTimes, false)
			if err != nil {
				return err
			}
			out = append(out, ks+" => "+vs)
			i++
			return nil
		})
		if err != nil {
			return err
		}
		if remaining > 0 {
			out = append(out, m.remainingText(remaining))
		}
		ctx.indentationLvl -= 2
		return nil
	})
	return out, err
}

// sortUnits sorts as ArrayPrototypeSort does with no comparator.
func sortUnits(s []string) {
	sort.SliceStable(s, func(i, j int) bool { return wtf8.Compare(s[i], s[j]) < 0 })
}

// formatSetIterInner is node's formatSetIterInner(ctx, recurseTimes, entries, state).
func (m *inspectMod) formatSetIterInner(ctx *inspectCtx, recurseTimes float64, entries []js.Value, state int) ([]string, error) {
	var out []string
	err := m.in("formatSetIterInner", 1897, 26, func() error {
		const fn = "formatSetIterInner"
		maxArrayLength, err := m.maxOf0(ctx, fn, 1897, 26)
		if err != nil {
			return err
		}
		maxLength := jsMin(maxArrayLength, float64(len(entries)))
		n, err := m.arrayLength(maxLength, fn, 1899, 18)
		if err != nil {
			return err
		}
		out = make([]string, n, n+1)
		ctx.indentationLvl += 2
		for i := range n {
			m.at(fn, 1902, 17)
			if out[i], err = m.formatValue(ctx, entries[i], recurseTimes, false); err != nil {
				return err
			}
		}
		ctx.indentationLvl -= 2
		if state == kWeak && !ctx.opt[optSorted].ToBoolean() {
			sortUnits(out)
		}
		if remaining := float64(len(entries)) - maxLength; remaining > 0 {
			out = append(out, m.remainingText(remaining))
		}
		return nil
	})
	return out, err
}

// formatMapIterInner is node's formatMapIterInner(ctx, recurseTimes, entries, state): entries holds
// key, value pairs.
func (m *inspectMod) formatMapIterInner(ctx *inspectCtx, recurseTimes float64, entries []js.Value, state int) ([]string, error) {
	var out []string
	err := m.in("formatMapIterInner", 1919, 26, func() error {
		const fn = "formatMapIterInner"
		maxArrayLength, err := m.maxOf0(ctx, fn, 1919, 26)
		if err != nil {
			return err
		}
		l := float64(len(entries)) / 2
		remaining := l - maxArrayLength
		n, err := m.arrayLength(jsMin(maxArrayLength, l), fn, 1924, 18)
		if err != nil {
			return err
		}
		out = make([]string, n, n+1)
		ctx.indentationLvl += 2
		for i := range n {
			pos := i * 2
			kLine, kCol, vLine, vCol := 1931, 12, 1931, 63
			if state != kWeak {
				kLine, kCol, vLine, vCol = 1942, 9, 1943, 9
			}
			m.at(fn, kLine, kCol)
			k, err := m.formatValue(ctx, entries[pos], recurseTimes, false)
			if err != nil {
				return err
			}
			m.at(fn, vLine, vCol)
			v, err := m.formatValue(ctx, entries[pos+1], recurseTimes, false)
			if err != nil {
				return err
			}
			if state == kWeak {
				out[i] = k + " => " + v
				continue
			}
			m.at(fn, 1945, 19)
			if out[i], err = m.reduceToSingleString(ctx, []string{k, v}, "", [2]string{"[", "]"}, kArrayExtrasType, recurseTimes, js.Value{}); err != nil {
				return err
			}
		}
		if state == kWeak && !ctx.opt[optSorted].ToBoolean() {
			sortUnits(out)
		}
		ctx.indentationLvl -= 2
		if remaining > 0 {
			out = append(out, m.remainingText(remaining))
		}
		return nil
	})
	return out, err
}

// formatWeakCollection is node's formatWeakCollection(ctx).
func (m *inspectMod) formatWeakCollection(ctx *inspectCtx, _ js.Value, _ float64) ([]string, error) {
	var s string
	err := m.in("formatWeakCollection", 1957, 15, func() (err error) {
		s, err = m.stylize(ctx, ctx.stylize, "ctx.stylize", "<items unknown>", "special")
		return err
	})
	return []string{s}, err
}

// formatWeakSet is node's formatWeakSet(ctx, value, recurseTimes).
func (m *inspectMod) formatWeakSet(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatWeakSet", 1962, 10, func() error {
		entries, _, _, err := m.r.CollectionEntries(value)
		if err != nil {
			return err
		}
		out, err = m.formatSetIterInner(ctx, recurseTimes, entries, kWeak)
		return err
	})
	return out, err
}

// formatWeakMap is node's formatWeakMap(ctx, value, recurseTimes).
func (m *inspectMod) formatWeakMap(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatWeakMap", 1967, 10, func() error {
		entries, _, _, err := m.r.CollectionEntries(value)
		if err != nil {
			return err
		}
		out, err = m.formatMapIterInner(ctx, recurseTimes, entries, kWeak)
		return err
	})
	return out, err
}

// formatIterator is node's formatIterator(braces, ctx, value, recurseTimes): the entries a Map or
// Set Iterator has yet to yield.
func (m *inspectMod) formatIterator(braces *[2]string, ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatIterator", 1975, 12, func() error {
		entries, pairs, _, err := m.r.CollectionEntries(value)
		if err != nil {
			return err
		}
		if pairs {
			if b, ok := strings.CutSuffix(braces[0], " Iterator] {"); ok {
				braces[0] = b + " Entries] {"
			}
			out, err = m.formatMapIterInner(ctx, recurseTimes, entries, kMapEntries)
			return err
		}
		m.at("formatIterator", 1978, 10)
		out, err = m.formatSetIterInner(ctx, recurseTimes, entries, kIterator)
		return err
	})
	return out, err
}

// formatPromise is node's formatPromise(ctx, value, recurseTimes).
func (m *inspectMod) formatPromise(ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatPromise", 1983, 35, func() error {
		const fn = "formatPromise"
		state, result, _, err := m.r.PromiseState(value)
		if err != nil {
			return err
		}
		if state == js.PromisePending {
			m.at(fn, 1985, 19)
			s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", "<pending>", "special")
			out = []string{s}
			return err
		}
		ctx.indentationLvl += 2
		m.at(fn, 1988, 17)
		str, err := m.formatValue(ctx, result, recurseTimes, false)
		if err != nil {
			return err
		}
		ctx.indentationLvl -= 2
		if state == js.PromiseRejected {
			m.at(fn, 1992, 16)
			s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", "<rejected>", "special")
			if err != nil {
				return err
			}
			str = s + " " + str
		}
		out = []string{str}
		return nil
	})
	return out, err
}

// formatNamespaceObject is node's formatNamespaceObject(keys, ctx, value, recurseTimes): an
// export still in its TDZ shows <uninitialized>.
func (m *inspectMod) formatNamespaceObject(keys []js.Value, ctx *inspectCtx, value js.Value, recurseTimes float64) ([]string, error) {
	var out []string
	err := m.in("formatNamespaceObject", 1723, 19, func() error {
		const fn = "formatNamespaceObject"
		r := m.r
		out = make([]string, len(keys))
		for i, key := range keys {
			m.at(fn, 1723, 19)
			s, err := m.formatProperty(ctx, value, recurseTimes, key, kObjectType, nil, value)
			if err == nil {
				out[i] = s
				continue
			}
			e, ok := thrown(err)
			if !ok {
				return err
			}
			isRef := r.IsNativeError(e)
			if isRef {
				m.at(fn, 1726, 40)
				name, err := e.Get("name")
				if err != nil {
					return err
				}
				isRef = name.IsString() && name.String() == "ReferenceError"
			}
			if !isRef {
				if err := m.internalAssert(fn, 1726, 7); err != nil {
					return err
				}
			}
			tmp, err := r.NewObject()
			if err != nil {
				return err
			}
			if err := tmp.SetKeyValue(key, m.str("")); err != nil {
				return err
			}
			m.at(fn, 1731, 19)
			if s, err = m.formatProperty(ctx, tmp, recurseTimes, key, kObjectType, nil, tmp); err != nil {
				return err
			}
			m.at(fn, 1736, 23)
			u, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", "<uninitialized>", "special")
			if err != nil {
				return err
			}
			out[i] = s[:strings.LastIndexByte(s, ' ')+1] + u
		}
		return nil
	})
	return out, err
}

// internalAssert is internal/assert's assert(false) at fn's line:col.
func (m *inspectMod) internalAssert(fn string, line, col int) error {
	a, err := builtin.Require(m.r, "internal/assert")
	if err != nil {
		return err
	}
	m.at(fn, line, col)
	_, err = m.r.Call(a, js.Value{}, m.r.Bool(false))
	return err
}

// getBoxedBase is node's getBoxedBase(value, ctx, keys, constructor, tag): what a Number, String,
// Boolean, BigInt or Symbol object shows, the index keys of a String object dropped from keys.
func (m *inspectMod) getBoxedBase(value js.Value, ctx *inspectCtx, keys *[]js.Value, constructor string, ctorNull bool, tag string) (string, error) {
	var out string
	err := m.in("getBoxedBase", 1198, 16, func() error {
		prim, _, err := m.r.BoxedPrimitive(value)
		if err != nil {
			return err
		}
		var typ string
		switch {
		case prim.IsNumber():
			typ = "Number"
		case prim.IsString():
			typ = "String"
			*keys = (*keys)[min(ulen(prim.String()), len(*keys)):]
		case prim.IsBool():
			typ = "Boolean"
		case prim.IsBigInt():
			typ = "BigInt"
		default:
			typ = "Symbol"
		}
		base := "[" + typ
		if typ != constructor || ctorNull {
			if ctorNull {
				base += " (null prototype)"
			} else {
				base += " (" + constructor + ")"
			}
		}
		m.at("getBoxedBase", 1198, 16)
		s, err := m.formatPrimitive(ctx, m.stylizeNoColorFn, "fn", prim)
		if err != nil {
			return err
		}
		base += ": " + s + "]"
		if tag != "" && (tag != constructor || ctorNull) {
			base += " [" + tag + "]"
		}
		if len(*keys) != 0 || ctx.stylize.SameAs(m.stylizeNoColorFn) {
			out = base
			return nil
		}
		m.at("getBoxedBase", 1204, 14)
		out, err = m.stylize(ctx, ctx.stylize, "ctx.stylize", base, strings.ToLower(typ))
		return err
	})
	return out, err
}

const jsSpaceClass = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var (
	classRegExp         = regexp.MustCompile(`^[` + jsSpaceClass + `]+[^(]*?[` + jsSpaceClass + `]*\{`)
	stripCommentsRegExp = regexp.MustCompile(`(//[^\n\r\x{2028}\x{2029}]*?\n)|(/\*(?:[^\n\r\x{2028}\x{2029}]|\n)*?\*/)`)
)

// toStr is a template literal's ToString of v.
func toStr(v js.Value) (string, error) {
	if v.IsString() {
		return v.String(), nil
	}
	return v.ToString()
}

// getFunctionBase is node's getFunctionBase(ctx, value, constructor, tag).
func (m *inspectMod) getFunctionBase(ctx *inspectCtx, value js.Value, constructor string, ctorNull bool, tag string) (string, error) {
	var out string
	err := m.in("getFunctionBase", 1229, 23, func() error {
		const fn = "getFunctionBase"
		src, err := m.u.callPrimordial("FunctionPrototypeToString", value)
		if err != nil {
			return err
		}
		stringified := src.String()
		if strings.HasPrefix(stringified, "class") && strings.HasSuffix(stringified, "}") {
			slice := stringified[5 : len(stringified)-1]
			if bracketIndex := strings.IndexByte(slice, '{'); bracketIndex != -1 &&
				(!strings.Contains(slice[:bracketIndex], "(") ||
					classRegExp.MatchString(stripCommentsRegExp.ReplaceAllLiteralString(slice, "undefined"))) {
				m.at(fn, 1238, 14)
				out, err = m.getClassBase(value, constructor, ctorNull, tag)
				return err
			}
		}
		typ := "Function"
		generator, _ := m.r.FunctionKind(value)
		async := goutil.IsAsyncFunction(m.r, value)
		if generator {
			typ = "Generator" + typ
		}
		if async {
			typ = "Async" + typ
		}
		base := "[" + typ
		if ctorNull {
			base += " (null prototype)"
		}
		m.at(fn, 1252, 13)
		name, err := value.Get("name")
		if err != nil {
			return err
		}
		if name.IsString() && name.String() == "" {
			base += " (anonymous)"
		} else {
			m.at(fn, 1255, 31)
			if name, err = value.Get("name"); err != nil {
				return err
			}
			var s string
			if name.IsString() {
				m.at(fn, 1255, 57)
				if name, err = value.Get("name"); err != nil {
					return err
				}
				if s, err = toStr(name); err != nil {
					return err
				}
			} else {
				m.at(fn, 1255, 87)
				if name, err = value.Get("name"); err != nil {
					return err
				}
				m.at(fn, 1255, 64)
				if s, err = m.formatValue(ctx, name, math.NaN(), false); err != nil {
					return err
				}
			}
			base += ": " + s
		}
		base += "]"
		if constructor != typ && !ctorNull {
			base += " " + constructor
		}
		if tag != "" && (constructor != tag || ctorNull) {
			base += " [" + tag + "]"
		}
		out = base
		return nil
	})
	return out, err
}

// getClassBase is node's getClassBase(value, constructor, tag).
func (m *inspectMod) getClassBase(value js.Value, constructor string, ctorNull bool, tag string) (string, error) {
	var out string
	err := m.in("getClassBase", 1208, 19, func() error {
		const fn = "getClassBase"
		hasName, err := m.hasOwn(value, m.str("name"))
		if err != nil {
			return err
		}
		name := "(anonymous)"
		if hasName {
			m.at(fn, 1209, 34)
			n, err := value.Get("name")
			if err != nil {
				return err
			}
			if n.ToBoolean() {
				m.at(fn, 1210, 23)
				if name, err = toStr(n); err != nil {
					return err
				}
			}
		}
		base := "class " + name
		if !ctorNull && constructor != "Function" {
			base += " [" + constructor + "]"
		}
		if tag != "" && (ctorNull || constructor != tag) {
			base += " [" + tag + "]"
		}
		if !ctorNull {
			m.at(fn, 1218, 23)
			proto, err := m.prototypeOf(value)
			if err != nil {
				return err
			}
			m.at(fn, 1218, 50)
			superName, err := goutil.Get(m.r, proto, m.str("name"))
			if err != nil {
				return err
			}
			if superName.ToBoolean() {
				m.at(fn, 1220, 27)
				s, err := toStr(superName)
				if err != nil {
					return err
				}
				base += " extends " + s
			}
		} else {
			base += " extends [null prototype]"
		}
		out = "[" + base + "]"
		return nil
	})
	return out, err
}

// identicalSequenceRange is node's identicalSequenceRange(a, b) of strings: the longest run of
// more than three entries of a, from the first entry of a that b holds, that b holds in order.
func identicalSequenceRange(a, b []string) (length, offset int) {
	for i := 0; i < len(a)-3; i++ {
		pos := -1
		for j, s := range b {
			if s == a[i] {
				pos = j
				break
			}
		}
		if pos == -1 {
			continue
		}
		rest := len(b) - pos
		if rest <= 3 {
			continue
		}
		l := 1
		maxLen := min(len(a)-i, rest)
		for maxLen > l && a[i+l] == b[pos+l] {
			l++
		}
		if l > 3 {
			return l, i
		}
	}
	return 0, 0
}

// getStackString is node's getStackString(ctx, error).
func (m *inspectMod) getStackString(ctx *inspectCtx, e js.Value) (string, error) {
	var out string
	err := m.in("getStackString", 1291, 13, func() error {
		const fn = "getStackString"
		stack, err := e.Get("stack")
		if err != nil {
			return err
		}
		if !stack.ToBoolean() {
			m.at(fn, 1297, 10)
			s, err := m.u.callPrimordial("ErrorPrototypeToString", e)
			out = s.String()
			return err
		}
		m.at(fn, 1292, 22)
		if stack, err = e.Get("stack"); err != nil {
			return err
		}
		if stack.IsString() {
			m.at(fn, 1293, 20)
			if stack, err = e.Get("stack"); err != nil {
				return err
			}
			out, err = toStr(stack)
			return err
		}
		m.at(fn, 1295, 31)
		if stack, err = e.Get("stack"); err != nil {
			return err
		}
		m.at(fn, 1295, 12)
		out, err = m.formatValue(ctx, stack, math.NaN(), false)
		return err
	})
	return out, err
}

// getStackFrames is node's getStackFrames(ctx, err, stack): stack's lines, a run of them that
// the stack of err's cause repeats cut short.
func (m *inspectMod) getStackFrames(ctx *inspectCtx, e js.Value, stack string) ([]string, error) {
	var frames []string
	err := m.in("getStackFrames", 1305, 8, func() error {
		const fn = "getStackFrames"
		frames = strings.Split(stack, "\n")
		cause, err := e.Get("cause")
		if err != nil {
			if _, ok := thrown(err); !ok {
				return err
			}
			cause = js.Value{}
		}
		if cause.IsNullish() {
			return nil
		}
		m.at(fn, 1311, 24)
		isErr, err := m.u.isErrorValue(cause)
		if err != nil || !isErr {
			return err
		}
		m.at(fn, 1312, 24)
		causeStack, err := m.getStackString(ctx, cause)
		if err != nil {
			return err
		}
		start := strings.Index(causeStack, "\n    at")
		if start == -1 {
			return nil
		}
		causeFrames := strings.Split(causeStack[start+1:], "\n")
		l, offset := identicalSequenceRange(frames, causeFrames)
		if l <= 0 {
			return nil
		}
		skipped := l - 2
		msg := "    ... " + strconv.Itoa(skipped) + " lines matching cause stack trace ..."
		m.at(fn, 1320, 48)
		s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", msg, "undefined")
		if err != nil {
			return err
		}
		frames = append(frames[:offset+1], append([]string{s}, frames[offset+1+skipped:]...)...)
		return nil
	})
	return frames, err
}

var (
	errorStartRegExp    = regexp.MustCompile(`^([A-Z][a-z_ A-Z0-9\[\]()-]+)(?::|\n {4}at)`)
	errorNameOnlyRegExp = regexp.MustCompile(`^([a-z_A-Z0-9-]*Error)$`)
	coreModuleRegExp    = regexp.MustCompile(`^ {4}at (?:[^/\\(]+ \(|)node:([^\n\r\x{2028}\x{2029}]+):\d+:\d+\)?$`)
	stackFrameAtNeedle  = "\n    at"
)

// improveStack is node's improveStack(stack, constructor, name, tag): stack with the error's name
// and constructor as inspect shows them.
func (m *inspectMod) improveStack(stack string, constructor string, ctorNull bool, name js.Value, tag string) (string, error) {
	var out string
	err := m.in("improveStack", 1331, 18, func() error {
		const fn = "improveStack"
		r := m.r
		var lenV js.Value
		var err error
		if name.IsString() {
			lenV = r.Number(float64(ulen(name.String())))
		} else if lenV, err = name.Get("length"); err != nil {
			return err
		}
		if !name.IsString() {
			m.at(fn, 1336, 10)
			search, err := toStr(name)
			if err != nil {
				return err
			}
			m.at(fn, 1337, 10)
			n2, err := toStr(name)
			if err != nil {
				return err
			}
			repl := n2 + " [" + strings.TrimSuffix(getPrefix(constructor, ctorNull, tag, "Error", ""), " ") + "]"
			m.at(fn, 1334, 13)
			s, err := m.u.callPrimordial("StringPrototypeReplace", m.str(stack), m.str(search), m.str(repl))
			if err != nil {
				return err
			}
			stack = s.String()
		}
		improve := ctorNull
		if !improve {
			m.at(fn, 1342, 8)
			if improve, err = m.stringCall("StringPrototypeEndsWith", name, m.str("Error")); err != nil {
				return err
			}
			if improve {
				m.at(fn, 1343, 7)
				if improve, err = m.stringCall("StringPrototypeStartsWith", m.str(stack), name); err != nil {
					return err
				}
			}
			if improve {
				improve = false
				if f, ok := num(lenV); ok {
					switch n := ulen(stack); {
					case float64(n) == f:
						improve = true
					case f >= 0 && f < float64(n) && f == math.Trunc(f):
						c, _ := wtf8.UnitAt(stack, int(f))
						improve = c == ':' || c == '\n'
					}
				}
			}
		}
		if !improve {
			out = stack
			return nil
		}
		fallback := "Error"
		if ctorNull {
			start := errorStartRegExp.FindStringSubmatch(stack)
			if start == nil {
				start = errorNameOnlyRegExp.FindStringSubmatch(stack)
			}
			fallback = ""
			if start != nil {
				fallback = start[1]
			}
			lenV = r.Number(float64(ulen(fallback)))
			if fallback == "" {
				fallback = "Error"
			}
		}
		prefix := strings.TrimSuffix(getPrefix(constructor, ctorNull, tag, fallback, ""), " ")
		if name.IsString() && name.String() == prefix {
			out = stack
			return nil
		}
		m.at(fn, 1355, 11)
		includes, err := m.stringCall("StringPrototypeIncludes", m.str(prefix), name)
		if err != nil {
			return err
		}
		rest := func(line, col int) (string, error) {
			if f, ok := num(lenV); ok {
				n := ulen(stack)
				start := 0
				switch {
				case math.IsNaN(f):
				case f < 0:
					start = max(n+int(math.Max(f, float64(-n))), 0)
				case f >= float64(n):
					start = n
				default:
					start = int(f)
				}
				return unitRange(stack, start, n), nil
			}
			m.at(fn, line, col)
			s, err := m.u.callPrimordial("StringPrototypeSlice", m.str(stack), lenV)
			return s.String(), err
		}
		if includes {
			if f, ok := num(lenV); ok && f == 0 {
				out = prefix + ": " + stack
				return nil
			}
			s, err := rest(1359, 31)
			out = prefix + s
			return err
		}
		m.at(fn, 1362, 31)
		n, err := toStr(name)
		if err != nil {
			return err
		}
		s, err := rest(1362, 39)
		out = prefix + " [" + n + "]" + s
		return err
	})
	return out, err
}

// stringCall is a String.prototype method primordial of a string this and argument, done in Go
// when both are strings.
func (m *inspectMod) stringCall(name string, this, arg js.Value) (bool, error) {
	if this.IsString() && arg.IsString() {
		s, a := this.String(), arg.String()
		switch name {
		case "StringPrototypeEndsWith":
			return strings.HasSuffix(s, a), nil
		case "StringPrototypeStartsWith":
			return strings.HasPrefix(s, a), nil
		case "StringPrototypeIncludes":
			return strings.Contains(s, a), nil
		}
	}
	res, err := m.u.callPrimordial(name, this, arg)
	if err != nil {
		return false, err
	}
	return res.ToBoolean(), nil
}

// removeDuplicateErrorKeys is node's removeDuplicateErrorKeys(ctx, keys, err, stack).
func (m *inspectMod) removeDuplicateErrorKeys(ctx *inspectCtx, keys *[]js.Value, e js.Value, stack string) error {
	if ctx.opt[optShowHidden].ToBoolean() || len(*keys) == 0 {
		return nil
	}
	return m.in("removeDuplicateErrorKeys", 1374, 38, func() error {
		const fn = "removeDuplicateErrorKeys"
		for _, name := range [...]string{"name", "message", "stack"} {
			index := -1
			for i, k := range *keys {
				if k.IsString() && k.String() == name {
					index = i
					break
				}
			}
			if index == -1 {
				continue
			}
			m.at(fn, 1374, 38)
			v, err := e.Get(name)
			if err != nil {
				return err
			}
			drop := !v.IsString()
			if !drop {
				m.at(fn, 1374, 95)
				if v, err = e.Get(name); err != nil {
					return err
				}
				m.at(fn, 1374, 61)
				if drop, err = m.stringCall("StringPrototypeIncludes", m.str(stack), v); err != nil {
					return err
				}
			}
			if drop {
				*keys = append((*keys)[:index:index], (*keys)[index+1:]...)
			}
		}
		return nil
	})
}

// markNodeModules is node's markNodeModules(ctx, line): the package names after node_modules
// separators stylized as modules.
func (m *inspectMod) markNodeModules(ctx *inspectCtx, line string) (string, error) {
	var out string
	err := m.in("markNodeModules", 1388, 21, func() error {
		var temp strings.Builder
		pos := 0
		isSep := func(c byte) bool { return c == '/' || c == '\\' }
		for i := 0; i+14 < len(line); i++ {
			if !isSep(line[i]) || line[i+1:i+13] != "node_modules" || !isSep(line[i+13]) {
				continue
			}
			k := i + 14
			end := -1
			for j := k + 1; j <= len(line); j++ {
				if c := line[j-1]; c == '\n' || c == '\r' || c == 0xE2 && j+1 < len(line) && line[j] == 0x80 && (line[j+1] == 0xA8 || line[j+1] == 0xA9) {
					break
				}
				if j < len(line) && isSep(line[j]) {
					end = j
					break
				}
			}
			if end == -1 {
				continue
			}
			temp.WriteString(line[pos:k])
			m.at("markNodeModules", 1388, 21)
			s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", line[k:end], "module")
			if err != nil {
				return err
			}
			temp.WriteString(s)
			pos = end
			i = end - 1
		}
		out = line
		if pos != 0 {
			out = temp.String() + line[pos:]
		}
		return nil
	})
	return out, err
}

// markCwd is node's markCwd(ctx, line, workingDirectory): the working directory in line stylized
// as undefined is, in grey.
func (m *inspectMod) markCwd(ctx *inspectCtx, line, workingDirectory string) (string, error) {
	var out string
	err := m.in("markCwd", 1412, 21, func() error {
		units := wtf8.Decode(line)
		wd := wtf8.Decode(workingDirectory)
		cwdStartPos := indexUnits(units, wd)
		if cwdStartPos == -1 {
			out = line
			return nil
		}
		cwdLength := len(wd)
		if cwdStartPos >= 7 && wtf8.Encode(units[cwdStartPos-7:cwdStartPos]) == "file://" {
			cwdLength += 7
			cwdStartPos -= 7
		}
		start := cwdStartPos
		if cwdStartPos > 0 && units[cwdStartPos-1] == '(' {
			start = cwdStartPos - 1
		}
		end := len(units)
		if start != cwdStartPos && units[len(units)-1] == ')' {
			end = len(units) - 1
		}
		workingDirectoryEndPos := min(cwdStartPos+cwdLength+1, len(units))
		cwdSlice := wtf8.Encode(units[start:workingDirectoryEndPos])
		m.at("markCwd", 1412, 21)
		s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", cwdSlice, "undefined")
		if err != nil {
			return err
		}
		tail := ""
		if workingDirectoryEndPos < end {
			tail = wtf8.Encode(units[workingDirectoryEndPos:end])
		}
		out = wtf8.Encode(units[:start]) + s + tail
		if end != len(units) {
			m.at("markCwd", 1415, 23)
			p, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", ")", "undefined")
			if err != nil {
				return err
			}
			out += p
		}
		return nil
	})
	return out, err
}

func indexUnits(s, sub []uint16) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j, c := range sub {
			if s[i+j] != c {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// formatError is node's formatError(err, constructor, tag, ctx, keys).
func (m *inspectMod) formatError(e js.Value, constructor string, ctorNull bool, tag string, ctx *inspectCtx, keys *[]js.Value) (string, error) {
	var out string
	err := m.in("formatError", 1434, 20, func() error {
		const fn = "formatError"
		r := m.r
		name, err := e.Get("name")
		if err != nil {
			return err
		}
		if name.IsNullish() {
			name = m.str("Error")
		} else {
			m.at(fn, 1434, 39)
			if name, err = e.Get("name"); err != nil {
				return err
			}
		}
		m.at(fn, 1435, 15)
		stack, err := m.getStackString(ctx, e)
		if err != nil {
			return err
		}
		m.at(fn, 1437, 3)
		if err := m.removeDuplicateErrorKeys(ctx, keys, e, stack); err != nil {
			return err
		}
		m.at(fn, 1439, 15)
		hasCause, err := e.Has("cause")
		if err != nil {
			return err
		}
		if hasCause && !hasStringKey(*keys, "cause") {
			*keys = append(*keys, m.str("cause"))
		}
		m.at(fn, 1445, 24)
		errs, err := e.Get("errors")
		if err != nil {
			return err
		}
		isArray := errs.IsArray()
		if r.IsProxy(errs) {
			m.at(fn, 1445, 7)
			a, err := m.u.callPrimordial("ArrayIsArray", errs)
			if err != nil {
				return err
			}
			isArray = a.ToBoolean()
		}
		if isArray && !hasStringKey(*keys, "errors") {
			*keys = append(*keys, m.str("errors"))
		}
		m.at(fn, 1450, 11)
		if stack, err = m.improveStack(stack, constructor, ctorNull, name, tag); err != nil {
			return err
		}
		pos, err := m.messagePos(e, stack)
		if err != nil {
			return err
		}
		stackStart := -1
		if from := byteOffset(stack, pos); from <= len(stack) {
			if i := strings.Index(stack[from:], stackFrameAtNeedle); i != -1 {
				stackStart = from + i
			}
		}
		if stackStart == -1 {
			stack = "[" + stack + "]"
		} else {
			newStack := stack[:stackStart]
			m.at(fn, 1463, 19)
			lines, err := m.getStackFrames(ctx, e, stack[stackStart+1:])
			if err != nil {
				return err
			}
			if ctx.opt[optColors].ToBoolean() {
				if newStack, err = m.colorFrames(ctx, newStack, lines); err != nil {
					return err
				}
			} else {
				newStack += "\n" + strings.Join(lines, "\n")
			}
			stack = newStack
		}
		if ctx.indentationLvl != 0 {
			stack = strings.ReplaceAll(stack, "\n", "\n"+spaces(ctx.indentationLvl))
		}
		out = stack
		return nil
	})
	return out, err
}

func hasStringKey(keys []js.Value, k string) bool {
	for _, x := range keys {
		if x.IsString() && x.String() == k {
			return true
		}
	}
	return false
}

// byteOffset is the byte offset in s of code unit u, for a u from a code-unit search: 0 for NaN or
// a negative u, len(s)+1 past the end.
func byteOffset(s string, u float64) int {
	switch {
	case math.IsNaN(u) || u <= 0:
		return 0
	case u > float64(len(s)):
		return len(s) + 1
	}
	if wtf8.IsASCII(s) {
		return int(u)
	}
	_, off := wtf8.Seek(s, 0, 0, int(u))
	return off
}

// messagePos is formatError's pos: where in stack the stack frames are looked for, past err's
// message when the stack holds it.
func (m *inspectMod) messagePos(e js.Value, stack string) (float64, error) {
	const fn = "formatError"
	r := m.r
	m.at(fn, 1453, 18)
	msg, err := e.Get("message")
	if err != nil {
		return 0, err
	}
	pos := -1.0
	if msg.ToBoolean() {
		m.at(fn, 1453, 63)
		if msg, err = e.Get("message"); err != nil {
			return 0, err
		}
		var p float64
		if msg.IsString() {
			p = -1
			if i := strings.Index(stack, msg.String()); i != -1 {
				p = float64(wtf8.CountUnits(stack[:i]))
			}
		} else {
			m.at(fn, 1453, 29)
			x, err := m.u.callPrimordial("StringPrototypeIndexOf", m.str(stack), msg)
			if err != nil {
				return 0, err
			}
			p, _ = x.ToNumber()
		}
		if p != 0 {
			pos = p
		}
	}
	if pos == -1 {
		return pos, nil
	}
	m.at(fn, 1455, 16)
	msg, err = e.Get("message")
	if err != nil {
		return 0, err
	}
	m.at(fn, 1455, 24)
	l, err := goutil.Get(r, msg, m.str("length"))
	if err != nil {
		return 0, err
	}
	sum, err := goutil.Add(r, r.Number(pos), l)
	if err != nil {
		return 0, err
	}
	if f, ok := num(sum); ok {
		return math.Trunc(f), nil
	}
	m.at(fn, 1457, 22)
	x, err := m.u.callPrimordial("StringPrototypeIndexOf", m.str(stack), m.str(stackFrameAtNeedle), sum)
	if err != nil {
		return 0, err
	}
	f, _ := x.ToNumber()
	if f == -1 {
		return math.Inf(1), nil
	}
	return f, nil
}

// colorFrames is formatError's colored stack: newStack and its frame lines, node's own grey, the
// packages of node_modules underlined, the working directory grey.
func (m *inspectMod) colorFrames(ctx *inspectCtx, newStack string, lines []string) (string, error) {
	const fn = "formatError"
	m.at(fn, 1466, 32)
	workingDirectory, hasCwd, err := m.safeGetCWD()
	if err != nil {
		return "", err
	}
	esmWorkingDirectory := ""
	esmKnown := false
	for _, line := range lines {
		if core := coreModuleRegExp.FindStringSubmatch(line); core != nil && builtin.Exists(core[1]) {
			m.at(fn, 1471, 32)
			s, err := m.stylize(ctx, ctx.stylize, "ctx.stylize", line, "undefined")
			if err != nil {
				return "", err
			}
			newStack += "\n" + s
			continue
		}
		newStack += "\n"
		m.at(fn, 1475, 18)
		if line, err = m.markNodeModules(ctx, line); err != nil {
			return "", err
		}
		if hasCwd {
			m.at(fn, 1477, 27)
			newLine, err := m.markCwd(ctx, line, workingDirectory)
			if err != nil {
				return "", err
			}
			if newLine == line {
				if !esmKnown {
					m.at(fn, 1479, 39)
					if esmWorkingDirectory, err = m.pathToFileURLHref(workingDirectory); err != nil {
						return "", err
					}
					esmKnown = true
				}
				m.at(fn, 1480, 25)
				if newLine, err = m.markCwd(ctx, line, esmWorkingDirectory); err != nil {
					return "", err
				}
			}
			line = newLine
		}
		newStack += line
	}
	return newStack, nil
}

// safeGetCWD is node's safeGetCWD(): process.cwd(), ok false when it throws.
func (m *inspectMod) safeGetCWD() (cwd string, ok bool, err error) {
	err = m.in("safeGetCWD", 1426, 32, func() error {
		f, err := m.u.processGet("cwd")
		if err != nil || !f.IsFunction() {
			return m.swallow(err)
		}
		p, err := m.u.processObject()
		if err != nil {
			return err
		}
		res, err := m.r.Call(f, p)
		if err != nil {
			return m.swallow(err)
		}
		if cwd, err = toStr(res); err != nil {
			return m.swallow(err)
		}
		ok = true
		return nil
	})
	return cwd, ok, err
}

// pathToFileURLHref is node's pathToFileUrlHref(filepath): internal/url's
// pathToFileURL(filepath).href.
func (m *inspectMod) pathToFileURLHref(path string) (string, error) {
	var out string
	err := m.in("pathToFileUrlHref", 180, 22, func() error {
		u, err := builtin.Require(m.r, "internal/url")
		if err != nil {
			return err
		}
		f, err := u.Get("pathToFileURL")
		if err != nil {
			return err
		}
		if !f.IsFunction() {
			return m.r.ThrowTypeError("internalUrl.pathToFileURL is not a function")
		}
		url, err := m.r.Call(f, u, m.str(path))
		if err != nil {
			return err
		}
		m.at("pathToFileUrlHref", 180, 45)
		href, err := goutil.Get(m.r, url, m.str("href"))
		if err != nil {
			return err
		}
		out, err = toStr(href)
		return err
	})
	return out, err
}
