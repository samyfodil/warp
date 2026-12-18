package util

import (
	"bytes"
	"encoding/binary"
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/util/comparisons, node 23.11.1's lib/internal/util/comparisons.js in Go: isDeepEqual,
// isDeepStrictEqual and isPartialStrictEqual, the deep comparisons of assert and of
// util.isDeepStrictEqual. Each of node's functions is a method here that runs in node's frame where
// it can run user code, moved to each operation that can as V8 shows the operation; what no user
// code can see is done in Go.

func init() { builtin.RegisterInternal("internal/util/comparisons", loadComparisons) }

type cmpMode uint8

const (
	kLoose cmpMode = iota
	kStrict
	kPartial
)

// cmpExports are the module's functions, by mode.
var cmpExports = [...]string{"isDeepEqual", "isDeepStrictEqual", "isPartialStrictEqual"}

type iteration uint8

const (
	kNoIterator iteration = iota
	kIsArray
	kIsSet
	kIsMap
)

// comparisons is internal/util/comparisons in a Runtime.
type comparisons struct {
	r *js.Runtime
	u *internalUtil
	f *goutil.Frames
	l *goutil.Lib

	exports [3]js.Value

	objectKeys, getOwnSymbols, hasEnumerableFn, hasOwnFn, getPrototypeOf js.Value
	arrayIsArray, objectToString, arrayFilter, uint8Array                js.Value
	errorCtor, assert, isKeyObject, isCryptoKey, isURL, isError          js.Value
	null, zero, one                                                      js.Value
	kKeyObject                                                           js.Value // internal/crypto/util's, on first use
}

func loadComparisons(r *js.Runtime, module js.Value) error {
	u, err := of(r)
	if err != nil {
		return err
	}
	c := &comparisons{r: r, u: u, f: goutil.NewFrames(r, "node:internal/util/comparisons"), l: goutil.NewLib(r)}
	kept := func(dst *js.Value, v js.Value, err error) error {
		if err == nil {
			*dst = v.Keep()
		}
		return err
	}
	prim := func(dst *js.Value, name string) error {
		v, err := u.primordial(name)
		return kept(dst, v, err)
	}
	export := func(dst *js.Value, mod, name string) error {
		m, err := builtin.Require(r, mod)
		if err != nil {
			return err
		}
		v, err := m.Get(name)
		return kept(dst, v, err)
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&c.objectKeys, "ObjectKeys"}, {&c.getOwnSymbols, "ObjectGetOwnPropertySymbols"},
		{&c.hasEnumerableFn, "ObjectPrototypePropertyIsEnumerable"}, {&c.hasOwnFn, "ObjectPrototypeHasOwnProperty"},
		{&c.getPrototypeOf, "ObjectGetPrototypeOf"}, {&c.arrayIsArray, "ArrayIsArray"},
		{&c.objectToString, "ObjectPrototypeToString"}, {&c.arrayFilter, "ArrayPrototypeFilter"},
		{&c.uint8Array, "Uint8Array"}, {&c.errorCtor, "Error"},
	} {
		if err := prim(p.dst, p.name); err != nil {
			return err
		}
	}
	a, err := builtin.Require(r, "internal/assert")
	if err := kept(&c.assert, a, err); err != nil {
		return err
	}
	if err := export(&c.isURL, "internal/url", "isURL"); err != nil {
		return err
	}
	if err := export(&c.isError, "internal/util", "isError"); err != nil {
		return err
	}
	if err := export(&c.isKeyObject, "internal/util/types", "isKeyObject"); err != nil {
		return err
	}
	if err := export(&c.isCryptoKey, "internal/util/types", "isCryptoKey"); err != nil {
		return err
	}
	null, err := r.ToValue(nil)
	if err := kept(&c.null, null, err); err != nil {
		return err
	}
	c.zero, c.one = r.Number(0).Keep(), r.Number(1).Keep()
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for i, name := range cmpExports {
		mode := cmpMode(i)
		fn, err := r.NewScopedMethod(name, 2, func(call js.FunctionCall) (js.Value, error) {
			eq, err := c.deepEqual(mode, call.This, call.Argument(0), call.Argument(1))
			return r.Bool(eq), err
		})
		if err != nil {
			return err
		}
		c.exports[i] = fn.Keep()
		if err := exports.Set(name, fn); err != nil {
			return err
		}
	}
	u.cmp = c
	return module.Set("exports", exports)
}

// deepEqual is the module's function of mode called on this: innerDeepEqual(val1, val2, mode).
func (c *comparisons) deepEqual(mode cmpMode, this, val1, val2 js.Value) (bool, error) {
	if !val1.IsObject() && !val2.IsObject() {
		return c.innerDeepEqual(val1, val2, mode, nil)
	}
	var eq bool
	err := c.f.Method(cmpExports[mode], 812+3*int(mode), 12, this, c.exports[mode], func() (err error) {
		eq, err = c.innerDeepEqual(val1, val2, mode, nil)
		return err
	})
	return eq, err
}

// CallDeepEqual is fn(a, b) for fn a function its caller read off internal/util/comparisons, as
// assert calls isDeepEqual and its kin: in Go while fn is still one of the module's own.
func CallDeepEqual(r *js.Runtime, fn, a, b js.Value) (bool, error) {
	if u, ok := r.Data(internalUtilKey{}).(*internalUtil); ok && u.cmp != nil {
		for i, e := range u.cmp.exports {
			if fn.SameAs(e) {
				return u.cmp.deepEqual(cmpMode(i), js.Value{}, a, b)
			}
		}
	}
	v, err := r.Call(fn, js.Value{}, a, b)
	return v.ToBoolean(), err
}

// at moves the running frame, name's, to line:col.
func (c *comparisons) at(name string, line, col int) { c.f.At(name, line, col) }

// in runs fn as a call of name, its frame at line:col until fn moves it.
func (c *comparisons) in(name string, line, col int, fn func() (bool, error)) (bool, error) {
	var out bool
	err := c.f.In(name, line, col, func() (err error) {
		out, err = fn()
		return err
	})
	return out, err
}

// forOf is the sites of a for-of loop of name at line: its iterable, its binding and its for.
func (c *comparisons) forOf(name string, line, iterable, binding, loop int) js.ForOfSites {
	return js.ForOfSites{
		Iterator: c.f.Site(name, line, iterable),
		Next:     c.f.Site(name, line, binding),
		Close:    c.f.Site(name, line, loop),
	}
}

// memos are node's memos, which find the cycles of a comparison.
type memos struct {
	set        *safeSet
	a, b, c, d js.Value
	deep       bool
}

// safeSet is node's SafeSet of the values a comparison has still to match: SameValueZero
// membership, in insertion order.
type safeSet struct {
	vals  []js.Value // a deleted value's place holds the zero Value
	head  int        // the places before head are all deleted
	n     int
	r     *js.Runtime // nil for a set that outlives the scope a Map indexing it would be made in
	index js.Value    // a Map from each value to its place, once the set is long
}

const safeSetIndexed = 16

// find is v's place in s, -1 when s has no v.
func (s *safeSet) find(v js.Value) (int, error) {
	if s.index.IsObject() {
		i, err := s.index.MapGet(v)
		if err != nil || !i.IsNumber() {
			return -1, err
		}
		f, err := i.ToNumber()
		return int(f), err
	}
	for i := s.head; i < len(s.vals); i++ {
		if x := s.vals[i]; x.Runtime() != nil && sameValueZero(x, v) {
			return i, nil
		}
	}
	return -1, nil
}

func (s *safeSet) add(v js.Value) error {
	i, err := s.find(v)
	if err != nil || i >= 0 {
		return err
	}
	s.vals = append(s.vals, v)
	s.n++
	if s.index.IsObject() {
		return s.index.MapSet(v, s.r.Number(float64(len(s.vals)-1)))
	}
	if s.r == nil || s.n <= safeSetIndexed {
		return nil
	}
	if s.index, err = s.r.NewMap(); err != nil {
		return err
	}
	for i := s.head; i < len(s.vals); i++ {
		if x := s.vals[i]; x.Runtime() != nil {
			if err := s.index.MapSet(x, s.r.Number(float64(i))); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *safeSet) delete(v js.Value) error {
	i, err := s.find(v)
	if err != nil || i < 0 {
		return err
	}
	s.vals[i] = js.Value{}
	s.n--
	for s.head < len(s.vals) && s.vals[s.head].Runtime() == nil {
		s.head++
	}
	if s.index.IsObject() {
		_, err = s.index.MapDelete(v)
		return err
	}
	for n := len(s.vals); n > s.head && s.vals[n-1].Runtime() == nil; n-- {
		s.vals = s.vals[:n-1]
	}
	return nil
}

// each runs fn on s's values in order until it returns true; fn may delete the value it is given.
func (s *safeSet) each(fn func(v js.Value) (bool, error)) (bool, error) {
	for i := s.head; i < len(s.vals); i++ {
		v := s.vals[i]
		if v.Runtime() == nil {
			continue
		}
		if done, err := fn(v); done || err != nil {
			return done, err
		}
	}
	return false, nil
}

// isNaN is NumberIsNaN(v).
func isNaN(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	f, err := v.ToNumber()
	return err == nil && math.IsNaN(f)
}

// objectType is typeof v === 'object' && v !== null.
func objectType(v js.Value) bool { return v.IsObject() && !v.IsFunction() }

// exotic reports whether v's own properties are a proxy's or a module namespace's, which user code
// answers or which throw: node's primordials, called on it, show V8's builtin frames around them.
func (c *comparisons) exotic(v js.Value) bool { return c.r.IsProxy(v) || c.r.IsModuleNamespace(v) }

// items are the elements of an array a builtin made.
func (c *comparisons) items(arr js.Value) ([]js.Value, error) {
	n, err := arr.Length()
	if err != nil {
		return nil, err
	}
	out := make([]js.Value, n)
	for i := range out {
		if out[i], err = arr.GetIndex(int64(i)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// keys is ObjectKeys(v).
func (c *comparisons) keys(v js.Value) ([]js.Value, error) {
	if !c.exotic(v) {
		return v.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, false)
	}
	arr, err := c.r.Call(c.objectKeys, js.Value{}, v)
	if err != nil {
		return nil, err
	}
	return c.items(arr)
}

// symbols is getOwnSymbols(v).
func (c *comparisons) symbols(v js.Value) ([]js.Value, error) {
	if !c.exotic(v) {
		return v.OwnPropertyNames(js.SkipStrings, false)
	}
	arr, err := c.r.Call(c.getOwnSymbols, js.Value{}, v)
	if err != nil {
		return nil, err
	}
	return c.items(arr)
}

// hasEnumerable is hasEnumerable(v, key).
func (c *comparisons) hasEnumerable(v, key js.Value) (bool, error) {
	if is, ok := c.r.PropertyIsEnumerable(v.Raw(), key.Raw()); ok {
		return is, nil
	}
	res, err := c.r.Call(c.hasEnumerableFn, js.Value{}, v, key)
	return res.ToBoolean(), err
}

// hasOwn is hasOwn(v, key).
func (c *comparisons) hasOwn(v, key js.Value) (bool, error) {
	if has, ok := c.r.HasOwnProperty(v.Raw(), key.Raw()); ok {
		return has, nil
	}
	res, err := c.r.Call(c.hasOwnFn, js.Value{}, v, key)
	return res.ToBoolean(), err
}

// isArray is ArrayIsArray(v).
func (c *comparisons) isArray(v js.Value) (bool, error) {
	if !c.r.IsProxy(v) {
		return v.IsArray(), nil
	}
	res, err := c.r.Call(c.arrayIsArray, js.Value{}, v)
	return res.ToBoolean(), err
}

// prototype is ObjectGetPrototypeOf(v).
func (c *comparisons) prototype(v js.Value) (js.Value, error) {
	if !c.exotic(v) {
		return v.Prototype()
	}
	return c.r.Call(c.getPrototypeOf, js.Value{}, v)
}

// toStringTag is ObjectPrototypeToString(v).
func (c *comparisons) toStringTag(v js.Value) (string, error) {
	if s, ok := c.r.ObjectProtoToString(v.Raw()); ok {
		return s, nil
	}
	s, err := c.r.Call(c.objectToString, js.Value{}, v)
	return s.String(), err
}

// get is o[key].
func (c *comparisons) get(o, key js.Value) (js.Value, error) {
	if v, ok := c.r.OwnData(o.Raw(), key.Raw()); ok {
		return v, nil
	}
	return o.GetKey(key)
}

// call is fn(...args), a function of another module's.
func (c *comparisons) call(fn js.Value, args ...js.Value) (bool, error) {
	res, err := c.r.Call(fn, js.Value{}, args...)
	return res.ToBoolean(), err
}

// invoke is o.name(...args), expr naming o.name in the TypeError when it is no function.
func (c *comparisons) invoke(o js.Value, name, expr string, args ...js.Value) (js.Value, error) {
	return c.l.Invoke(o, name, expr, args...)
}

func (c *comparisons) invokeBool(o js.Value, name, expr string, args ...js.Value) (bool, error) {
	res, err := c.l.Invoke(o, name, expr, args...)
	return res.ToBoolean(), err
}

// lt is a < b.
func (c *comparisons) lt(a, b js.Value) (bool, error) {
	if a.IsNumber() && b.IsNumber() {
		x, errX := a.ToNumber()
		y, errY := b.ToNumber()
		if errX == nil && errY == nil {
			return x < y, nil
		}
	}
	return c.r.LessThan(a, b)
}

// remaining is a.size - aPos < set.size at line, the - at col and the < at ltCol.
func (c *comparisons) remaining(fn string, line, col, ltCol int, size js.Value, aPos, left int) (bool, error) {
	c.at(fn, line, col)
	d, err := goutil.Sub(c.r, size, c.r.Number(float64(aPos)))
	if err != nil {
		return false, err
	}
	c.at(fn, line, ltCol)
	return c.lt(d, c.r.Number(float64(left)))
}

// beyond is aPos > lenA - lenB + i at line: the - at sub, the + at add, the > at gt.
func (c *comparisons) beyond(fn string, line, sub, add, gt int, aPos int, lenA, lenB js.Value, i int) (bool, error) {
	c.at(fn, line, sub)
	d, err := goutil.Sub(c.r, lenA, lenB)
	if err != nil {
		return false, err
	}
	c.at(fn, line, add)
	s, err := goutil.Add(c.r, d, c.r.Number(float64(i)))
	if err != nil {
		return false, err
	}
	c.at(fn, line, gt)
	return c.lt(s, c.r.Number(float64(aPos)))
}

// entry is the destructuring { 0: key, 1: item } of e at line, the targets at keyCol and itemCol,
// expr naming e as V8 does in its TypeError for a nullish one.
func (c *comparisons) entry(fn string, line, keyCol, itemCol int, e js.Value, expr string) (key, item js.Value, err error) {
	c.at(fn, line, keyCol)
	if e.IsNullish() {
		return key, item, c.r.ThrowTypeError("Cannot destructure property '0' of '%s' as it is %s.", expr, e.String())
	}
	if key, err = goutil.Get(c.r, e, c.zero); err != nil {
		return key, item, err
	}
	c.at(fn, line, itemCol)
	item, err = goutil.Get(c.r, e, c.one)
	return key, item, err
}

// fail is assert.fail(message) at line:col of fn.
func (c *comparisons) fail(fn string, line, col int, message string) error {
	c.at(fn, line, col)
	msg, err := c.r.ToValue(message)
	if err != nil {
		return err
	}
	_, err = c.invoke(c.assert, "fail", "assert.fail", msg)
	return err
}

// innerDeepEqual is innerDeepEqual(val1, val2, mode, memos): its frame and its scope's Values only
// for two objects, or for == of a function, since nothing else runs user code.
func (c *comparisons) innerDeepEqual(val1, val2 js.Value, mode cmpMode, m *memos) (bool, error) {
	if val1.StrictEquals(val2) {
		if val1.IsNumber() {
			if f, err := val1.ToNumber(); err == nil && f == 0 {
				return mode == kLoose || val1.SameAs(val2), nil
			}
		}
		return true, nil
	}
	o1, o2 := objectType(val1), objectType(val2)
	if mode != kLoose {
		if val1.IsNumber() {
			return isNaN(val1) && isNaN(val2), nil
		}
		if !o1 || !o2 {
			return false, nil
		}
	} else if !o1 || !o2 {
		if o1 || o2 {
			return false, nil
		}
		return c.looseEqual(val1, val2)
	}
	var eq bool
	err := c.f.In("innerDeepEqual", 194, 30, func() error {
		return c.r.HandleScope(func() (err error) {
			eq, err = c.objects(val1, val2, mode, m)
			return err
		})
	})
	return eq, err
}

// looseEqual is val1 == val2 || (NumberIsNaN(val1) && NumberIsNaN(val2)) of two that are no objects
// but may be functions, which == converts.
func (c *comparisons) looseEqual(val1, val2 js.Value) (eq bool, err error) {
	if val1.IsFunction() || val2.IsFunction() {
		err = c.f.In("innerDeepEqual", 201, 21, func() (err error) {
			eq, err = c.r.Equals(val1, val2)
			return err
		})
	} else {
		eq, err = c.r.Equals(val1, val2)
	}
	if err != nil {
		return false, err
	}
	return eq || isNaN(val1) && isNaN(val2), nil
}

// objects is innerDeepEqual's comparison of two objects, in its frame.
func (c *comparisons) objects(val1, val2 js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "innerDeepEqual"
	if mode == kStrict {
		c.at(fn, 194, 30)
		p1, err := c.prototype(val1)
		if err != nil {
			return false, err
		}
		c.at(fn, 194, 61)
		p2, err := c.prototype(val2)
		if err != nil || !p1.StrictEquals(p2) {
			return false, err
		}
	}
	c.at(fn, 209, 19)
	tag1, err := c.toStringTag(val1)
	if err != nil {
		return false, err
	}
	c.at(fn, 210, 19)
	tag2, err := c.toStringTag(val2)
	if err != nil || tag1 != tag2 {
		return false, err
	}
	c.at(fn, 216, 7)
	isArr, err := c.isArray(val1)
	if err != nil {
		return false, err
	}
	if isArr {
		return c.arrays(val1, val2, mode, m)
	}
	if tag1 == "[object Object]" {
		c.at(fn, 231, 12)
		return c.keyCheck(val1, val2, mode, m, kNoIterator, nil, false)
	}
	class1 := c.r.InternalClass(val1)
	switch {
	case class1 == "Date":
		if c.r.InternalClass(val2) != "Date" {
			return false, nil
		}
		t1, ok1 := val1.DateValue()
		t2, ok2 := val2.DateValue()
		if !ok1 || !ok2 || t1 != t2 {
			return false, nil
		}
	case class1 == "RegExp":
		if c.r.InternalClass(val2) != "RegExp" {
			return false, nil
		}
		c.at(fn, 238, 29)
		if ok, err := c.areSimilarRegExps(val1, val2); err != nil || !ok {
			return false, err
		}
	case val1.IsArrayBufferView():
		return c.views(val1, val2, mode, m)
	case val1.IsSet():
		return c.collections(val1, val2, mode, m, val2.IsSet(), 269, kIsSet, 272)
	case val1.IsMap():
		return c.collections(val1, val2, mode, m, val2.IsMap(), 275, kIsMap, 278)
	case c.anyArrayBuffer(val1, class1):
		if !c.anyArrayBuffer(val2, c.r.InternalClass(val2)) {
			return false, nil
		}
		if ok, err := c.arrayBuffers(val1, val2, mode); err != nil || !ok {
			return false, err
		}
	default:
		ok, done, err := c.others(val1, val2, mode, m, class1)
		if err != nil || done {
			return ok, err
		}
	}
	c.at(fn, 341, 10)
	return c.keyCheck(val1, val2, mode, m, kNoIterator, nil, false)
}

func (c *comparisons) anyArrayBuffer(v js.Value, class string) bool {
	return class == "ArrayBuffer" || c.r.IsSharedArrayBuffer(v)
}

// arrays is innerDeepEqual's comparison of an array val1.
func (c *comparisons) arrays(val1, val2 js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "innerDeepEqual"
	c.at(fn, 218, 10)
	isArr, err := c.isArray(val2)
	if err != nil || !isArr {
		return false, err
	}
	c.at(fn, 219, 15)
	len1, err := c.l.Get(val1, "length")
	if err != nil {
		return false, err
	}
	c.at(fn, 219, 31)
	len2, err := c.l.Get(val2, "length")
	if err != nil {
		return false, err
	}
	if !len1.StrictEquals(len2) {
		if mode != kPartial {
			return false, nil
		}
		c.at(fn, 219, 68)
		if len1, err = c.l.Get(val1, "length"); err != nil {
			return false, err
		}
		c.at(fn, 219, 82)
		if len2, err = c.l.Get(val2, "length"); err != nil {
			return false, err
		}
		c.at(fn, 219, 75)
		if lt, err := c.lt(len1, len2); err != nil || lt {
			return false, err
		}
	}
	filter := js.OnlyEnumerable
	if mode == kLoose {
		filter |= js.SkipSymbols
	}
	c.at(fn, 224, 19)
	keys2, err := val2.OwnPropertyNames(filter, true)
	if err != nil {
		return false, err
	}
	if mode != kPartial {
		c.at(fn, 226, 26)
		keys1, err := val1.OwnPropertyNames(filter, true)
		if err != nil || len(keys2) != len(keys1) {
			return false, err
		}
	}
	c.at(fn, 229, 12)
	return c.keyCheck(val1, val2, mode, m, kIsArray, keys2, true)
}

// views is innerDeepEqual's comparison of a typed array or DataView val1.
func (c *comparisons) views(val1, val2 js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "innerDeepEqual"
	name1 := c.r.TypedArrayName(val1)
	if name1 != c.r.TypedArrayName(val2) {
		return false, nil
	}
	partial := false
	if mode == kPartial {
		c.at(fn, 246, 35)
		l1, err := c.l.Get(val1, "byteLength")
		if err != nil {
			return false, err
		}
		c.at(fn, 246, 55)
		l2, err := c.l.Get(val2, "byteLength")
		if err != nil {
			return false, err
		}
		partial = !l1.StrictEquals(l2)
	}
	var ok bool
	var err error
	switch {
	case partial:
		c.at(fn, 247, 12)
		ok, err = c.isPartialArrayBufferView(val1, val2)
	case mode == kLoose && (name1 == "Float32Array" || name1 == "Float64Array"):
		ok = c.areSimilarFloatArrays(val1, val2, name1 == "Float32Array")
	default:
		c.at(fn, 254, 17)
		ok, err = c.areSimilarTypedArrays(val1, val2)
	}
	if err != nil || !ok {
		return false, err
	}
	filter := js.OnlyEnumerable
	if mode == kLoose {
		filter |= js.SkipSymbols
	}
	c.at(fn, 261, 19)
	keys2, err := val2.OwnPropertyNames(filter, true)
	if err != nil {
		return false, err
	}
	if mode != kPartial {
		c.at(fn, 263, 26)
		keys1, err := val1.OwnPropertyNames(filter, true)
		if err != nil || len(keys2) != len(keys1) {
			return false, err
		}
	}
	c.at(fn, 266, 12)
	return c.keyCheck(val1, val2, mode, m, kNoIterator, keys2, true)
}

// collections is innerDeepEqual's comparison of a Set or Map val1 at line (the size check) and at
// checkLine (its keyCheck); same tells val2 of the same kind.
func (c *comparisons) collections(val1, val2 js.Value, mode cmpMode, m *memos, same bool, line int, it iteration, checkLine int) (bool, error) {
	const fn = "innerDeepEqual"
	if !same {
		return false, nil
	}
	c.at(fn, line, 15)
	s1, err := c.l.Get(val1, "size")
	if err != nil {
		return false, err
	}
	c.at(fn, line, 29)
	s2, err := c.l.Get(val2, "size")
	if err != nil {
		return false, err
	}
	if !s1.StrictEquals(s2) {
		if mode != kPartial {
			return false, nil
		}
		c.at(fn, line, 64)
		if s1, err = c.l.Get(val1, "size"); err != nil {
			return false, err
		}
		c.at(fn, line, 76)
		if s2, err = c.l.Get(val2, "size"); err != nil {
			return false, err
		}
		c.at(fn, line, 69)
		if lt, err := c.lt(s1, s2); err != nil || lt {
			return false, err
		}
	}
	c.at(fn, checkLine, 12)
	return c.keyCheck(val1, val2, mode, m, it, nil, false)
}

// arrayBuffers is innerDeepEqual's comparison of two ArrayBuffers or SharedArrayBuffers.
func (c *comparisons) arrayBuffers(val1, val2 js.Value, mode cmpMode) (bool, error) {
	const fn = "innerDeepEqual"
	whole := mode != kPartial
	if !whole {
		c.at(fn, 283, 35)
		l1, err := c.l.Get(val1, "byteLength")
		if err != nil {
			return false, err
		}
		c.at(fn, 283, 55)
		l2, err := c.l.Get(val2, "byteLength")
		if err != nil {
			return false, err
		}
		whole = l1.StrictEquals(l2)
	}
	if whole {
		c.at(fn, 284, 12)
		return c.areEqualArrayBuffers(val1, val2)
	}
	c.at(fn, 287, 37)
	a, err := c.r.Construct(c.uint8Array, js.Value{}, val1)
	if err != nil {
		return false, err
	}
	c.at(fn, 287, 59)
	b, err := c.r.Construct(c.uint8Array, js.Value{}, val2)
	if err != nil {
		return false, err
	}
	return c.isPartialUint8Array(a, b), nil
}

// others is innerDeepEqual's comparison of what is no array, plain object, date, regular expression,
// view, Set, Map or buffer: done when it has the answer, else keyCheck has.
func (c *comparisons) others(val1, val2 js.Value, mode cmpMode, m *memos, class1 string) (ok, done bool, err error) {
	const fn = "innerDeepEqual"
	c.at(fn, 290, 14)
	isErr, err := c.call(c.isError, val1)
	if err != nil {
		return false, true, err
	}
	if isErr {
		c.at(fn, 293, 10)
		if isErr, err = c.call(c.isError, val2); err != nil || !isErr {
			return false, true, err
		}
		for i, prop := range [...]string{"message", "name", "cause", "errors"} {
			c.at(fn, 294+i, 10)
			if ok, err := c.isEnumerableOrIdentical(val1, val2, prop, mode, m); err != nil || !ok {
				return false, true, err
			}
		}
		cause := c.l.Key("cause")
		c.at(fn, 300, 11)
		has2, err := c.hasOwn(val2, cause)
		if err != nil {
			return false, true, err
		}
		c.at(fn, 301, 10)
		has1, err := c.hasOwn(val1, cause)
		if err != nil {
			return false, true, err
		}
		if has2 != has1 && (mode != kPartial || has2) {
			return false, true, nil
		}
		return false, false, nil
	}
	if p1, isBoxed, err := c.r.BoxedPrimitive(val1); err != nil || isBoxed {
		if err != nil {
			return false, true, err
		}
		p2, isBoxed2, err := c.r.BoxedPrimitive(val2)
		if err != nil || !isBoxed2 || p1.TypeOf() != p2.TypeOf() {
			return false, true, err
		}
		if p1.IsNumber() && !p1.SameAs(p2) || !p1.IsNumber() && !p1.StrictEquals(p2) {
			return false, true, nil
		}
		return false, false, nil
	}
	c.at(fn, 308, 14)
	isArr2, err := c.isArray(val2)
	if err != nil {
		return false, true, err
	}
	class2 := c.r.InternalClass(val2)
	if isArr2 || val2.IsArrayBufferView() || val2.IsSet() || val2.IsMap() || class2 == "Date" || class2 == "RegExp" ||
		c.anyArrayBuffer(val2, class2) {
		return false, true, nil
	}
	if _, isBoxed2, err := c.r.BoxedPrimitive(val2); err != nil || isBoxed2 || c.r.IsNativeError(val2) {
		return false, true, err
	}
	c.at(fn, 317, 19)
	if isInst, err := c.r.InstanceOf(val2, c.errorCtor); err != nil || isInst {
		return false, true, err
	}
	c.at(fn, 319, 14)
	isKey, err := c.call(c.isKeyObject, val1)
	if err != nil {
		return false, true, err
	}
	if isKey {
		c.at(fn, 320, 10)
		if isKey, err = c.call(c.isKeyObject, val2); err != nil || !isKey {
			return false, true, err
		}
		c.at(fn, 320, 37)
		if eq, err := c.invokeBool(val1, "equals", "val1.equals", val2); err != nil || !eq {
			return false, true, err
		}
		return false, false, nil
	}
	c.at(fn, 323, 14)
	isCrypto, err := c.call(c.isCryptoKey, val1)
	if err != nil {
		return false, true, err
	}
	if isCrypto {
		ok, err := c.cryptoKeys(val1, val2, mode, m)
		return false, err != nil || !ok, err
	}
	if class1 == "WeakMap" || class1 == "WeakSet" {
		return false, true, nil
	}
	c.at(fn, 335, 14)
	isURL, err := c.call(c.isURL, val1)
	if err != nil || !isURL {
		return false, err != nil, err
	}
	c.at(fn, 336, 10)
	if isURL, err = c.call(c.isURL, val2); err != nil || !isURL {
		return false, true, err
	}
	c.at(fn, 336, 30)
	h1, err := c.l.Get(val1, "href")
	if err != nil {
		return false, true, err
	}
	c.at(fn, 336, 44)
	h2, err := c.l.Get(val2, "href")
	if err != nil || !h1.StrictEquals(h2) {
		return false, true, err
	}
	return false, false, nil
}

// cryptoKeys is innerDeepEqual's comparison of a CryptoKey val1.
func (c *comparisons) cryptoKeys(val1, val2 js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "innerDeepEqual"
	if !c.kKeyObject.IsSymbol() {
		c.at(fn, 324, 20)
		util, err := builtin.Require(c.r, "internal/crypto/util")
		if err != nil {
			return false, err
		}
		c.at(fn, 324, 52)
		k, err := c.l.Get(util, "kKeyObject")
		if err != nil {
			return false, err
		}
		c.kKeyObject = k.Keep()
	}
	c.at(fn, 325, 10)
	if ok, err := c.call(c.isCryptoKey, val2); err != nil || !ok {
		return false, err
	}
	c.at(fn, 326, 12)
	e1, err := c.l.Get(val1, "extractable")
	if err != nil {
		return false, err
	}
	c.at(fn, 326, 33)
	e2, err := c.l.Get(val2, "extractable")
	if err != nil || !e1.StrictEquals(e2) {
		return false, err
	}
	for _, p := range [...]struct {
		line, col1, col2 int
		key              string
	}{{327, 28, 44, "algorithm"}, {328, 28, 41, "usages"}} {
		c.at(fn, p.line, p.col1)
		x, err := c.l.Get(val1, p.key)
		if err != nil {
			return false, err
		}
		c.at(fn, p.line, p.col2)
		y, err := c.l.Get(val2, p.key)
		if err != nil {
			return false, err
		}
		c.at(fn, p.line, 8)
		if ok, err := c.innerDeepEqual(x, y, mode, m); err != nil || !ok {
			return false, err
		}
	}
	c.at(fn, 329, 27)
	x, err := goutil.Get(c.r, val1, c.kKeyObject)
	if err != nil {
		return false, err
	}
	c.at(fn, 329, 45)
	y, err := goutil.Get(c.r, val2, c.kKeyObject)
	if err != nil {
		return false, err
	}
	c.at(fn, 329, 8)
	return c.innerDeepEqual(x, y, mode, m)
}

// areSimilarRegExps is areSimilarRegExps(a, b).
func (c *comparisons) areSimilarRegExps(a, b js.Value) (bool, error) {
	return c.in("areSimilarRegExps", 75, 12, func() (bool, error) {
		for _, p := range [...]struct {
			line, col1, col2 int
			key              string
		}{{75, 12, 25, "source"}, {76, 12, 24, "flags"}, {77, 12, 28, "lastIndex"}} {
			c.at("areSimilarRegExps", p.line, p.col1)
			x, err := c.l.Get(a, p.key)
			if err != nil {
				return false, err
			}
			c.at("areSimilarRegExps", p.line, p.col2)
			y, err := c.l.Get(b, p.key)
			if err != nil || !x.StrictEquals(y) {
				return false, err
			}
		}
		return true, nil
	})
}

// isPartialUint8Array is isPartialUint8Array(a, b) of two Uint8Arrays.
func (c *comparisons) isPartialUint8Array(a, b js.Value) bool {
	x, _ := c.r.Bytes(a)
	y, _ := c.r.Bytes(b)
	lenA, lenB := len(x), len(y)
	if lenA < lenB {
		return false
	}
	offsetA := 0
	for offsetB := 0; offsetB < lenB; offsetB++ {
		for x[offsetA] != y[offsetB] {
			offsetA++
			if offsetA > lenA-lenB+offsetB {
				return false
			}
		}
		offsetA++
	}
	return true
}

// uint8View is new Uint8Array(v.buffer, v.byteOffset, v.byteLength) at line, its reads at the cols
// and the new at newCol.
func (c *comparisons) uint8View(fn string, line, newCol, bufCol, offCol, lenCol int, v js.Value) (js.Value, error) {
	var args [3]js.Value
	for i, p := range [...]struct {
		col int
		key string
	}{{bufCol, "buffer"}, {offCol, "byteOffset"}, {lenCol, "byteLength"}} {
		c.at(fn, line, p.col)
		x, err := c.l.Get(v, p.key)
		if err != nil {
			return js.Value{}, err
		}
		args[i] = x
	}
	c.at(fn, line, newCol)
	return c.r.Construct(c.uint8Array, js.Value{}, args[:]...)
}

// isPartialArrayBufferView is isPartialArrayBufferView(a, b).
func (c *comparisons) isPartialArrayBufferView(a, b js.Value) (bool, error) {
	const fn = "isPartialArrayBufferView"
	return c.in(fn, 100, 9, func() (bool, error) {
		c.at(fn, 100, 9)
		l1, err := c.l.Get(a, "byteLength")
		if err != nil {
			return false, err
		}
		c.at(fn, 100, 24)
		l2, err := c.l.Get(b, "byteLength")
		if err != nil {
			return false, err
		}
		c.at(fn, 100, 20)
		if lt, err := c.lt(l1, l2); err != nil || lt {
			return false, err
		}
		x, err := c.uint8View(fn, 104, 5, 22, 32, 46, a)
		if err != nil {
			return false, err
		}
		y, err := c.uint8View(fn, 105, 5, 22, 32, 46, b)
		if err != nil {
			return false, err
		}
		return c.isPartialUint8Array(x, y), nil
	})
}

// areSimilarFloatArrays is areSimilarFloatArrays(a, b) of two Float32Arrays or Float64Arrays of the
// same kind: element by element, ===.
func (c *comparisons) areSimilarFloatArrays(a, b js.Value, f32 bool) bool {
	x, _ := c.r.Bytes(a)
	y, _ := c.r.Bytes(b)
	if len(x) != len(y) {
		return false
	}
	size := 8
	if f32 {
		size = 4
	}
	for i := 0; i+size <= len(x); i += size {
		var p, q float64
		if f32 {
			p = float64(math.Float32frombits(binary.LittleEndian.Uint32(x[i:])))
			q = float64(math.Float32frombits(binary.LittleEndian.Uint32(y[i:])))
		} else {
			p = math.Float64frombits(binary.LittleEndian.Uint64(x[i:]))
			q = math.Float64frombits(binary.LittleEndian.Uint64(y[i:]))
		}
		if p != q {
			return false
		}
	}
	return true
}

// areSimilarTypedArrays is areSimilarTypedArrays(a, b).
func (c *comparisons) areSimilarTypedArrays(a, b js.Value) (bool, error) {
	const fn = "areSimilarTypedArrays"
	return c.in(fn, 123, 9, func() (bool, error) {
		c.at(fn, 123, 9)
		l1, err := c.l.Get(a, "byteLength")
		if err != nil {
			return false, err
		}
		c.at(fn, 123, 26)
		l2, err := c.l.Get(b, "byteLength")
		if err != nil || !l1.StrictEquals(l2) {
			return false, err
		}
		x, err := c.uint8View(fn, 126, 18, 35, 45, 59, a)
		if err != nil {
			return false, err
		}
		y, err := c.uint8View(fn, 127, 18, 35, 45, 59, b)
		if err != nil {
			return false, err
		}
		return c.bytesEqual(x, y), nil
	})
}

// bytesEqual is compare(a, b) === 0 of two Uint8Arrays.
func (c *comparisons) bytesEqual(a, b js.Value) bool {
	x, _ := c.r.Bytes(a)
	y, _ := c.r.Bytes(b)
	return bytes.Equal(x, y)
}

// areEqualArrayBuffers is areEqualArrayBuffers(buf1, buf2).
func (c *comparisons) areEqualArrayBuffers(buf1, buf2 js.Value) (bool, error) {
	const fn = "areEqualArrayBuffers"
	return c.in(fn, 131, 15, func() (bool, error) {
		c.at(fn, 131, 15)
		l1, err := c.l.Get(buf1, "byteLength")
		if err != nil {
			return false, err
		}
		c.at(fn, 131, 35)
		l2, err := c.l.Get(buf2, "byteLength")
		if err != nil || !l1.StrictEquals(l2) {
			return false, err
		}
		c.at(fn, 132, 13)
		x, err := c.r.Construct(c.uint8Array, js.Value{}, buf1)
		if err != nil {
			return false, err
		}
		c.at(fn, 132, 35)
		y, err := c.r.Construct(c.uint8Array, js.Value{}, buf2)
		if err != nil {
			return false, err
		}
		return c.bytesEqual(x, y), nil
	})
}

// isEnumerableOrIdentical is isEnumerableOrIdentical(val1, val2, prop, mode, memos).
func (c *comparisons) isEnumerableOrIdentical(val1, val2 js.Value, prop string, mode cmpMode, m *memos) (bool, error) {
	const fn = "isEnumerableOrIdentical"
	return c.in(fn, 162, 10, func() (bool, error) {
		c.at(fn, 162, 10)
		if en, err := c.hasEnumerable(val2, c.l.Key(prop)); err != nil || en {
			return en, err
		}
		if mode == kPartial {
			c.at(fn, 163, 34)
			v, err := c.l.Get(val2, prop)
			if err != nil || v.IsUndefined() {
				return err == nil, err
			}
			if prop == "message" {
				c.at(fn, 163, 85)
				v, err := c.l.Get(val2, prop)
				if err != nil || goutil.Is(v, "") {
					return err == nil, err
				}
			}
		}
		c.at(fn, 164, 26)
		x, err := c.l.Get(val1, prop)
		if err != nil {
			return false, err
		}
		c.at(fn, 164, 38)
		y, err := c.l.Get(val2, prop)
		if err != nil {
			return false, err
		}
		c.at(fn, 164, 7)
		return c.innerDeepEqual(x, y, mode, m)
	})
}

// getEnumerables is getEnumerables(val, keys).length: ArrayPrototypeFilter calling node's arrow on
// each key.
func (c *comparisons) getEnumerables(val js.Value, keys []js.Value) (js.Value, error) {
	var out js.Value
	err := c.f.In("getEnumerables", 345, 10, func() error {
		arr, err := c.r.NewArray(keys...)
		if err != nil {
			return err
		}
		pred, err := goutil.ScopedFunction(c.r, "", 1, func(call js.FunctionCall) (js.Value, error) {
			var en bool
			err := c.f.In("", 345, 46, func() (err error) {
				en, err = c.hasEnumerable(val, call.Argument(0))
				return err
			})
			return c.r.Bool(en), err
		})
		if err != nil {
			return err
		}
		out, err = c.r.Call(c.arrayFilter, js.Value{}, arr, pred)
		return err
	})
	return out, err
}

// keyCheck is keyCheck(val1, val2, mode, memos, iterationType, keys2); arrayLike tells keys2 given.
func (c *comparisons) keyCheck(val1, val2 js.Value, mode cmpMode, m *memos, it iteration, keys2 []js.Value, arrayLike bool) (bool, error) {
	const fn = "keyCheck"
	return c.in(fn, 359, 13, func() (bool, error) {
		var err error
		if !arrayLike {
			c.at(fn, 359, 13)
			if keys2, err = c.keys(val2); err != nil {
				return false, err
			}
		}
		for _, key := range keys2 {
			c.at(fn, 365, 12)
			if en, err := c.hasEnumerable(val1, key); err != nil || !en {
				return false, err
			}
		}
		if !arrayLike {
			if ok, err := c.symbolKeys(val1, val2, mode, &keys2); err != nil || !ok {
				return false, err
			}
		}
		if len(keys2) == 0 {
			if it == kNoIterator {
				return true, nil
			}
			empty := false
			if it == kIsArray {
				c.at(fn, 421, 45)
				n, err := c.l.Get(val2, "length")
				if err != nil {
					return false, err
				}
				empty = goutil.IsNumber(n, 0)
			}
			if !empty {
				c.at(fn, 422, 14)
				n, err := c.l.Get(val2, "size")
				if err != nil {
					return false, err
				}
				empty = goutil.IsNumber(n, 0)
			}
			if empty {
				return true, nil
			}
		}
		if m == nil {
			m = &memos{a: val1, b: val2}
			c.at(fn, 436, 12)
			return c.objEquiv(val1, val2, mode, keys2, m, it)
		}
		if m.set == nil {
			if !m.deep {
				if m.a.StrictEquals(val1) && m.b.StrictEquals(val2) {
					return true, nil
				}
				m.c, m.d, m.deep = val1, val2, true
				c.at(fn, 447, 22)
				eq, err := c.objEquiv(val1, val2, mode, keys2, m, it)
				m.deep = false
				return eq, err
			}
			m.set = &safeSet{}
			for _, v := range [...]js.Value{m.a, m.b, m.c, m.d} {
				if err := m.set.add(v); err != nil {
					return false, err
				}
			}
		}
		set := m.set
		size := set.n
		if err := set.add(val1); err != nil {
			return false, err
		}
		if err := set.add(val2); err != nil {
			return false, err
		}
		if size == set.n {
			return true, nil
		}
		c.at(fn, 467, 17)
		eq, err := c.objEquiv(val1, val2, mode, keys2, m, it)
		if err != nil {
			return false, err
		}
		if err := set.delete(val1); err != nil {
			return false, err
		}
		return eq, set.delete(val2)
	})
}

// symbolKeys is keyCheck's comparison of the symbol keys of two objects that are no arrays or
// views, the enumerable ones of the pair added to keys2.
func (c *comparisons) symbolKeys(val1, val2 js.Value, mode cmpMode, keys2 *[]js.Value) (bool, error) {
	const fn = "keyCheck"
	if mode == kPartial {
		c.at(fn, 374, 26)
		syms, err := c.symbols(val2)
		if err != nil {
			return false, err
		}
		for _, key := range syms {
			c.at(fn, 377, 15)
			en2, err := c.hasEnumerable(val2, key)
			if err != nil {
				return false, err
			}
			if en2 {
				c.at(fn, 378, 18)
				if en1, err := c.hasEnumerable(val1, key); err != nil || !en1 {
					return false, err
				}
				*keys2 = append(*keys2, key)
			}
		}
		return true, nil
	}
	c.at(fn, 385, 33)
	keys1, err := c.keys(val1)
	if err != nil || len(*keys2) != len(keys1) {
		return false, err
	}
	if mode != kStrict {
		return true, nil
	}
	c.at(fn, 390, 27)
	symsA, err := c.symbols(val1)
	if err != nil {
		return false, err
	}
	line, count := 410, 0
	if len(symsA) != 0 {
		line = 404
		for _, key := range symsA {
			c.at(fn, 394, 15)
			en1, err := c.hasEnumerable(val1, key)
			if err != nil {
				return false, err
			}
			if en1 {
				c.at(fn, 395, 18)
				if en2, err := c.hasEnumerable(val2, key); err != nil || !en2 {
					return false, err
				}
				*keys2 = append(*keys2, key)
				count++
			} else {
				c.at(fn, 400, 22)
				if en2, err := c.hasEnumerable(val2, key); err != nil || en2 {
					return false, err
				}
			}
		}
	}
	c.at(fn, line, 29)
	symsB, err := c.symbols(val2)
	if err != nil {
		return false, err
	}
	if len(symsA) != 0 && len(symsA) == len(symsB) || len(symsA) == 0 && len(symsB) == 0 {
		return true, nil
	}
	c.at(fn, line+2, 13)
	enumerable, err := c.getEnumerables(val2, symsB)
	if err != nil {
		return false, err
	}
	c.at(fn, line+2, 47)
	n, err := c.l.Get(enumerable, "length")
	return err == nil && goutil.IsNumber(n, float64(count)), err
}

// objEquiv is objEquiv(a, b, mode, keys2, memos, iterationType).
func (c *comparisons) objEquiv(a, b js.Value, mode cmpMode, keys2 []js.Value, m *memos, it iteration) (bool, error) {
	const fn = "objEquiv"
	return c.in(fn, 774, 28, func() (bool, error) {
		for _, key := range keys2 {
			c.at(fn, 774, 28)
			x, err := c.get(a, key)
			if err != nil {
				return false, err
			}
			c.at(fn, 774, 36)
			y, err := c.get(b, key)
			if err != nil {
				return false, err
			}
			c.at(fn, 774, 12)
			if eq, err := c.innerDeepEqual(x, y, mode, m); err != nil || !eq {
				return false, err
			}
		}
		switch it {
		case kIsArray:
			if mode == kPartial {
				c.at(fn, 782, 14)
				return c.partialArrayEquiv(a, b, mode, m)
			}
			return c.arrayEquiv(a, b, mode, m)
		case kIsSet:
			c.at(fn, 798, 10)
			return c.setEquiv(a, b, mode, m)
		case kIsMap:
			c.at(fn, 802, 10)
			return c.mapEquiv(a, b, mode, m)
		}
		return true, nil
	})
}

// arrayEquiv is objEquiv's loop over the elements of two arrays, in its frame.
func (c *comparisons) arrayEquiv(a, b js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "objEquiv"
	for i := 0; ; i++ {
		c.at(fn, 784, 27)
		n, err := c.l.Get(a, "length")
		if err != nil {
			return false, err
		}
		c.at(fn, 784, 23)
		if more, err := c.lt(c.r.Number(float64(i)), n); err != nil || !more {
			return err == nil, err
		}
		c.at(fn, 785, 28)
		x, err := a.GetIndex(int64(i))
		if err != nil {
			return false, err
		}
		c.at(fn, 785, 34)
		y, err := b.GetIndex(int64(i))
		if err != nil {
			return false, err
		}
		c.at(fn, 785, 12)
		if eq, err := c.innerDeepEqual(x, y, mode, m); err != nil || !eq {
			return false, err
		}
		sparseA, err := c.isHole(fn, 788, a, i)
		if err != nil {
			return false, err
		}
		sparseB, err := c.isHole(fn, 789, b, i)
		if err != nil || sparseA != sparseB {
			return false, err
		}
		if sparseA {
			c.at(fn, 794, 16)
			return c.sparseArrayEquiv(a, b, mode, m, i)
		}
	}
}

// isHole is a[i] === undefined && !hasOwn(a, i) at line, the read at col 26 and hasOwn at 48.
func (c *comparisons) isHole(fn string, line int, a js.Value, i int) (bool, error) {
	c.at(fn, line, 26)
	x, err := a.GetIndex(int64(i))
	if err != nil || !x.IsUndefined() {
		return false, err
	}
	c.at(fn, line, 48)
	has, err := c.hasOwn(a, c.r.Number(float64(i)))
	return !has, err
}

// sparseArrayEquiv is sparseArrayEquiv(a, b, mode, memos, i).
func (c *comparisons) sparseArrayEquiv(a, b js.Value, mode cmpMode, m *memos, i int) (bool, error) {
	const fn = "sparseArrayEquiv"
	return c.in(fn, 756, 17, func() (bool, error) {
		c.at(fn, 756, 17)
		keysA, err := c.keys(a)
		if err != nil {
			return false, err
		}
		c.at(fn, 757, 17)
		keysB, err := c.keys(b)
		if err != nil || len(keysA) != len(keysB) {
			return false, err
		}
		for ; i < len(keysA); i++ {
			key := keysA[i]
			c.at(fn, 763, 10)
			if has, err := c.hasOwn(b, key); err != nil || !has {
				return false, err
			}
			c.at(fn, 763, 45)
			x, err := c.get(a, key)
			if err != nil {
				return false, err
			}
			c.at(fn, 763, 53)
			y, err := c.get(b, key)
			if err != nil {
				return false, err
			}
			c.at(fn, 763, 29)
			if eq, err := c.innerDeepEqual(x, y, mode, m); err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	})
}

// partialArrayEquiv is partialArrayEquiv(a, b, mode, memos).
func (c *comparisons) partialArrayEquiv(a, b js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "partialArrayEquiv"
	return c.in(fn, 733, 25, func() (bool, error) {
		aPos := 0
		for i := 0; ; i++ {
			c.at(fn, 733, 25)
			n, err := c.l.Get(b, "length")
			if err != nil {
				return false, err
			}
			c.at(fn, 733, 21)
			if more, err := c.lt(c.r.Number(float64(i)), n); err != nil || !more {
				return err == nil, err
			}
			c.at(fn, 734, 21)
			bi, err := b.GetIndex(int64(i))
			if err != nil {
				return false, err
			}
			if bi.IsUndefined() {
				c.at(fn, 734, 43)
				has, err := c.hasOwn(b, c.r.Number(float64(i)))
				if err != nil {
					return false, err
				}
				if !has {
					c.at(fn, 736, 14)
					return c.partialSparseArrayEquiv(a, b, mode, m, aPos, i)
				}
			}
			for {
				sparse, err := c.hole(fn, 738, 26, 51, a, aPos)
				if err != nil {
					return false, err
				}
				if sparse {
					c.at(fn, 746, 14)
					return c.partialSparseArrayEquiv(a, b, mode, m, aPos, i)
				}
				c.at(fn, 739, 29)
				x, err := a.GetIndex(int64(aPos))
				if err != nil {
					return false, err
				}
				c.at(fn, 739, 38)
				y, err := b.GetIndex(int64(i))
				if err != nil {
					return false, err
				}
				c.at(fn, 739, 13)
				eq, err := c.innerDeepEqual(x, y, mode, m)
				if err != nil {
					return false, err
				}
				if eq {
					break
				}
				aPos++
				c.at(fn, 741, 20)
				lenA, err := c.l.Get(a, "length")
				if err != nil {
					return false, err
				}
				c.at(fn, 741, 31)
				lenB, err := c.l.Get(b, "length")
				if err != nil {
					return false, err
				}
				if past, err := c.beyond(fn, 741, 27, 38, 16, aPos, lenA, lenB, i); err != nil || past {
					return false, err
				}
			}
			aPos++
		}
	})
}

// hole is a[i] === undefined && !hasOwn(a, i) at line, the read at col and hasOwn at hasCol.
func (c *comparisons) hole(fn string, line, col, hasCol int, a js.Value, i int) (bool, error) {
	c.at(fn, line, col)
	x, err := a.GetIndex(int64(i))
	if err != nil || !x.IsUndefined() {
		return false, err
	}
	c.at(fn, line, hasCol)
	has, err := c.hasOwn(a, c.r.Number(float64(i)))
	return !has, err
}

// partialSparseArrayEquiv is partialSparseArrayEquiv(a, b, mode, memos, startA, startB).
func (c *comparisons) partialSparseArrayEquiv(a, b js.Value, mode cmpMode, m *memos, startA, startB int) (bool, error) {
	const fn = "partialSparseArrayEquiv"
	return c.in(fn, 713, 17, func() (bool, error) {
		keysOf := func(line int, v js.Value, start int) (js.Value, error) {
			c.at(fn, line, 17)
			keys, err := c.keys(v)
			if err != nil {
				return js.Value{}, err
			}
			arr, err := c.r.NewArray(keys...)
			if err != nil {
				return js.Value{}, err
			}
			c.at(fn, line, 31)
			return c.invoke(arr, "slice", "ObjectKeys(...).slice", c.r.Number(float64(start)))
		}
		keysA, err := keysOf(713, a, startA)
		if err != nil {
			return false, err
		}
		keysB, err := keysOf(714, b, startB)
		if err != nil {
			return false, err
		}
		c.at(fn, 715, 13)
		lenA, err := c.l.Get(keysA, "length")
		if err != nil {
			return false, err
		}
		c.at(fn, 715, 28)
		lenB, err := c.l.Get(keysB, "length")
		if err != nil {
			return false, err
		}
		c.at(fn, 715, 20)
		if lt, err := c.lt(lenA, lenB); err != nil || lt {
			return false, err
		}
		aPos := 0
		for i := 0; ; i++ {
			c.at(fn, 718, 29)
			if lenB, err = c.l.Get(keysB, "length"); err != nil {
				return false, err
			}
			c.at(fn, 718, 21)
			if more, err := c.lt(c.r.Number(float64(i)), lenB); err != nil || !more {
				return err == nil, err
			}
			c.at(fn, 719, 23)
			keyB, err := goutil.Get(c.r, keysB, c.r.Number(float64(i)))
			if err != nil {
				return false, err
			}
			for {
				c.at(fn, 720, 35)
				keyA, err := goutil.Get(c.r, keysA, c.r.Number(float64(aPos)))
				if err != nil {
					return false, err
				}
				c.at(fn, 720, 29)
				x, err := c.get(a, keyA)
				if err != nil {
					return false, err
				}
				c.at(fn, 720, 45)
				y, err := c.get(b, keyB)
				if err != nil {
					return false, err
				}
				c.at(fn, 720, 13)
				eq, err := c.innerDeepEqual(x, y, mode, m)
				if err != nil {
					return false, err
				}
				if eq {
					break
				}
				aPos++
				c.at(fn, 722, 24)
				if lenA, err = c.l.Get(keysA, "length"); err != nil {
					return false, err
				}
				c.at(fn, 722, 39)
				if lenB, err = c.l.Get(keysB, "length"); err != nil {
					return false, err
				}
				if past, err := c.beyond(fn, 722, 31, 46, 16, aPos, lenA, lenB, i); err != nil || past {
					return false, err
				}
			}
			aPos++
		}
	})
}

// setHasEqualElement is setHasEqualElement(set, val1, mode, memo).
func (c *comparisons) setHasEqualElement(set *safeSet, val1 js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "setHasEqualElement"
	return c.in(fn, 477, 9, func() (bool, error) {
		return set.each(func(val2 js.Value) (bool, error) {
			c.at(fn, 477, 9)
			eq, err := c.innerDeepEqual(val1, val2, mode, m)
			if err != nil || !eq {
				return false, err
			}
			return true, set.delete(val2)
		})
	})
}

// looseKind is what findLooseMatchingPrimitives(prim) returns.
type looseKind uint8

const (
	looseNull looseKind = iota
	looseUndefined
	looseFalse
	looseTrue
)

// findLooseMatchingPrimitives is findLooseMatchingPrimitives(prim).
func findLooseMatchingPrimitives(prim js.Value) looseKind {
	switch {
	case prim.IsUndefined():
		return looseNull
	case prim.IsNull():
		return looseUndefined
	case prim.IsSymbol():
		return looseFalse
	case prim.IsString(), prim.IsNumber():
		if f, err := prim.ToNumber(); err == nil && math.IsNaN(f) {
			return looseFalse
		}
	}
	return looseTrue
}

// looseAlternative is the null or undefined of kind.
func (c *comparisons) looseAlternative(kind looseKind) js.Value {
	if kind == looseNull {
		return c.null
	}
	return js.Value{}
}

// setMightHaveLoosePrim is setMightHaveLoosePrim(a, b, prim).
func (c *comparisons) setMightHaveLoosePrim(a, b, prim js.Value) (bool, error) {
	const fn = "setMightHaveLoosePrim"
	kind := findLooseMatchingPrimitives(prim)
	if kind >= looseFalse {
		return kind == looseTrue, nil
	}
	alt := c.looseAlternative(kind)
	return c.in(fn, 517, 13, func() (bool, error) {
		c.at(fn, 517, 13)
		if has, err := c.invokeBool(b, "has", "b.has", alt); err != nil || has {
			return false, err
		}
		c.at(fn, 517, 32)
		return c.invokeBool(a, "has", "a.has", alt)
	})
}

// mapMightHaveLoosePrim is mapMightHaveLoosePrim(a, b, prim, item2, memo).
func (c *comparisons) mapMightHaveLoosePrim(a, b, prim, item2 js.Value, m *memos) (bool, error) {
	const fn = "mapMightHaveLoosePrim"
	kind := findLooseMatchingPrimitives(prim)
	if kind >= looseFalse {
		return kind == looseTrue, nil
	}
	alt := c.looseAlternative(kind)
	return c.in(fn, 525, 19, func() (bool, error) {
		c.at(fn, 525, 19)
		item1, err := c.invoke(a, "get", "a.get", alt)
		if err != nil {
			return false, err
		}
		if item1.IsUndefined() {
			c.at(fn, 526, 34)
			if has, err := c.invokeBool(a, "has", "a.has", alt); err != nil || !has {
				return false, err
			}
		}
		c.at(fn, 527, 8)
		if eq, err := c.innerDeepEqual(item1, item2, kLoose, m); err != nil || !eq {
			return false, err
		}
		c.at(fn, 530, 13)
		if has, err := c.invokeBool(b, "has", "b.has", alt); err != nil || has {
			return false, err
		}
		c.at(fn, 530, 30)
		return c.innerDeepEqual(item1, item2, kLoose, m)
	})
}

// partialObjectSetEquiv is partialObjectSetEquiv(a, b, mode, set, memo).
func (c *comparisons) partialObjectSetEquiv(a, b js.Value, mode cmpMode, set *safeSet, m *memos) (bool, error) {
	const fn = "partialObjectSetEquiv"
	return c.in(fn, 535, 21, func() (bool, error) {
		aPos := 0
		res, done := false, false
		err := c.r.ForOfAt(a, c.forOf(fn, 535, 21, 14, 3), func(val js.Value) error {
			aPos++
			c.at(fn, 537, 12)
			has, err := c.invokeBool(b, "has", "b.has", val)
			if err != nil {
				return err
			}
			if !has {
				c.at(fn, 537, 24)
				eq, err := c.setHasEqualElement(set, val, mode, m)
				if err != nil {
					return err
				}
				if eq && set.n == 0 {
					res, done = true, true
					return js.BreakLoop
				}
			}
			c.at(fn, 540, 11)
			size, err := c.l.Get(a, "size")
			if err != nil {
				return err
			}
			if short, err := c.remaining(fn, 540, 16, 23, size, aPos, set.n); err != nil || short {
				done = err == nil
				return breakOn(err)
			}
			return nil
		})
		if err != nil || done {
			return res, err
		}
		return false, c.fail(fn, 545, 10, "Unreachable code")
	})
}

// breakOn is err, or BreakLoop for none.
func breakOn(err error) error {
	if err != nil {
		return err
	}
	return js.BreakLoop
}

// setObjectEquiv is setObjectEquiv(a, b, mode, set, memo).
func (c *comparisons) setObjectEquiv(a, b js.Value, mode cmpMode, set *safeSet, m *memos) (bool, error) {
	const fn = "setObjectEquiv"
	return c.in(fn, 550, 41, func() (bool, error) {
		if mode != kLoose {
			c.at(fn, 550, 41)
			size, err := c.l.Get(a, "size")
			if err != nil {
				return false, err
			}
			if goutil.IsNumber(size, float64(set.n)) {
				res := true
				err := c.r.ForOfAt(a, c.forOf(fn, 551, 23, 16, 5), func(val js.Value) error {
					c.at(fn, 552, 12)
					eq, err := c.setHasEqualElement(set, val, mode, m)
					if err != nil || eq {
						return err
					}
					res = false
					return js.BreakLoop
				})
				return res && err == nil, err
			}
		}
		if mode == kPartial {
			c.at(fn, 559, 12)
			return c.partialObjectSetEquiv(a, b, mode, set, m)
		}
		res := true
		err := c.r.ForOfAt(a, c.forOf(fn, 562, 21, 14, 3), func(val js.Value) error {
			line, hasCol, setCol := 565, 14, 27
			if !val.IsNull() && !objectType(val) {
				if mode != kLoose {
					return nil
				}
				line, hasCol, setCol = 569, 18, 16
			}
			c.at(fn, line, hasCol)
			has, err := c.invokeBool(b, "has", "b.has", val)
			if err != nil || has {
				return err
			}
			if line == 569 {
				line = 570
			}
			c.at(fn, line, setCol)
			eq, err := c.setHasEqualElement(set, val, mode, m)
			if err != nil || eq {
				return err
			}
			res = false
			return js.BreakLoop
		})
		if err != nil || !res {
			return false, err
		}
		return set.n == 0, nil
	})
}

// setEquiv is setEquiv(a, b, mode, memo).
func (c *comparisons) setEquiv(a, b js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "setEquiv"
	return c.in(fn, 581, 21, func() (bool, error) {
		var set *safeSet
		res, done := false, false
		err := c.r.ForOfAt(b, c.forOf(fn, 581, 21, 14, 3), func(val js.Value) error {
			c.at(fn, 582, 12)
			has, err := c.invokeBool(a, "has", "a.has", val)
			if err != nil || has {
				return err
			}
			if !objectType(val) {
				might := false
				if mode == kLoose {
					c.at(fn, 584, 32)
					if might, err = c.setMightHaveLoosePrim(a, b, val); err != nil {
						return err
					}
				}
				if !might {
					done = true
					return js.BreakLoop
				}
			}
			if set == nil {
				c.at(fn, 589, 15)
				size, err := c.l.Get(a, "size")
				if err != nil {
					return err
				}
				if goutil.IsNumber(size, 1) {
					c.at(fn, 590, 35)
					values, err := c.invoke(a, "values", "a.values")
					if err != nil {
						return err
					}
					c.at(fn, 590, 44)
					next, err := c.invoke(values, "next", "a.values(...).next")
					if err != nil {
						return err
					}
					c.at(fn, 590, 51)
					val1, err := c.l.Get(next, "value")
					if err != nil {
						return err
					}
					c.at(fn, 590, 18)
					res, err = c.innerDeepEqual(val1, val, mode, m)
					done = err == nil
					return breakOn(err)
				}
				set = &safeSet{r: c.r}
			}
			return set.add(val)
		})
		if err != nil || done {
			return res, err
		}
		if set != nil {
			c.at(fn, 602, 12)
			return c.setObjectEquiv(a, b, mode, set, m)
		}
		return true, nil
	})
}

// mapHasEqualEntry is mapHasEqualEntry(set, map, key1, item1, mode, memo).
func (c *comparisons) mapHasEqualEntry(set *safeSet, mp, key1, item1 js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "mapHasEqualEntry"
	return c.in(fn, 613, 9, func() (bool, error) {
		return set.each(func(key2 js.Value) (bool, error) {
			c.at(fn, 613, 9)
			eq, err := c.innerDeepEqual(key1, key2, mode, m)
			if err != nil || !eq {
				return false, err
			}
			c.at(fn, 614, 33)
			item2, err := c.invoke(mp, "get", "map.get", key2)
			if err != nil {
				return false, err
			}
			c.at(fn, 614, 7)
			if eq, err = c.innerDeepEqual(item1, item2, mode, m); err != nil || !eq {
				return false, err
			}
			return true, set.delete(key2)
		})
	})
}

// partialObjectMapEquiv is partialObjectMapEquiv(a, b, mode, set, memo).
func (c *comparisons) partialObjectMapEquiv(a, b js.Value, mode cmpMode, set *safeSet, m *memos) (bool, error) {
	const fn = "partialObjectMapEquiv"
	return c.in(fn, 625, 39, func() (bool, error) {
		aPos := 0
		res, done := false, false
		err := c.r.ForOfAt(a, c.forOf(fn, 625, 39, 14, 3), func(e js.Value) error {
			key1, item1, err := c.entry(fn, 625, 19, 28, e, ".for")
			if err != nil {
				return err
			}
			aPos++
			if objectType(key1) {
				c.at(fn, 629, 9)
				eq, err := c.mapHasEqualEntry(set, b, key1, item1, mode, m)
				if err != nil {
					return err
				}
				if eq && set.n == 0 {
					res, done = true, true
					return js.BreakLoop
				}
			}
			c.at(fn, 633, 11)
			size, err := c.l.Get(a, "size")
			if err != nil {
				return err
			}
			if short, err := c.remaining(fn, 633, 16, 23, size, aPos, set.n); err != nil || short {
				done = err == nil
				return breakOn(err)
			}
			return nil
		})
		if err != nil || done {
			return res, err
		}
		return false, c.fail(fn, 638, 10, "Unreachable code")
	})
}

// mapObjectEquivalence is mapObjectEquivalence(a, b, mode, set, memo).
func (c *comparisons) mapObjectEquivalence(a, b js.Value, mode cmpMode, set *safeSet, m *memos) (bool, error) {
	const fn = "mapObjectEquivalence"
	return c.in(fn, 643, 41, func() (bool, error) {
		if mode != kLoose {
			c.at(fn, 643, 41)
			size, err := c.l.Get(a, "size")
			if err != nil {
				return false, err
			}
			if goutil.IsNumber(size, float64(set.n)) {
				res := true
				err := c.r.ForOfAt(a, c.forOf(fn, 644, 41, 16, 5), func(e js.Value) error {
					key1, item1, err := c.entry(fn, 644, 21, 30, e, ".for")
					if err != nil {
						return err
					}
					c.at(fn, 645, 12)
					eq, err := c.mapHasEqualEntry(set, b, key1, item1, mode, m)
					if err != nil || eq {
						return err
					}
					res = false
					return js.BreakLoop
				})
				return res && err == nil, err
			}
		}
		if mode == kPartial {
			c.at(fn, 652, 12)
			return c.partialObjectMapEquiv(a, b, mode, set, m)
		}
		res, done := false, false
		err := c.r.ForOfAt(a, c.forOf(fn, 654, 39, 14, 3), func(e js.Value) error {
			key1, item1, err := c.entry(fn, 654, 19, 28, e, ".for")
			if err != nil {
				return err
			}
			if objectType(key1) {
				c.at(fn, 656, 12)
				eq, err := c.mapHasEqualEntry(set, b, key1, item1, mode, m)
				if err != nil || eq {
					return err
				}
				done = true
				return js.BreakLoop
			}
			if set.n == 0 {
				res, done = true, true
				return js.BreakLoop
			}
			if mode != kLoose {
				return nil
			}
			c.at(fn, 661, 19)
			has, err := c.invokeBool(b, "has", "b.has", key1)
			if err != nil {
				return err
			}
			if has {
				c.at(fn, 662, 42)
				item2, err := c.invoke(b, "get", "b.get", key1)
				if err != nil {
					return err
				}
				c.at(fn, 662, 18)
				if eq, err := c.innerDeepEqual(item1, item2, mode, m); err != nil || eq {
					return err
				}
			}
			c.at(fn, 663, 16)
			eq, err := c.mapHasEqualEntry(set, b, key1, item1, mode, m)
			if err != nil || eq {
				return err
			}
			done = true
			return js.BreakLoop
		})
		if err != nil || done {
			return res, err
		}
		return set.n == 0, nil
	})
}

// mapEquiv is mapEquiv(a, b, mode, memo).
func (c *comparisons) mapEquiv(a, b js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "mapEquiv"
	return c.in(fn, 673, 39, func() (bool, error) {
		var set *safeSet
		res, done := false, false
		err := c.r.ForOfAt(b, c.forOf(fn, 673, 39, 14, 3), func(e js.Value) error {
			key2, item2, err := c.entry(fn, 673, 19, 28, e, ".for")
			if err != nil {
				return err
			}
			if objectType(key2) {
				if set == nil {
					c.at(fn, 676, 15)
					size, err := c.l.Get(a, "size")
					if err != nil {
						return err
					}
					if goutil.IsNumber(size, 1) {
						res, err = c.onlyEntry(a, key2, item2, mode, m)
						done = err == nil
						return breakOn(err)
					}
					set = &safeSet{r: c.r}
				}
				return set.add(key2)
			}
			c.at(fn, 687, 23)
			item1, err := c.invoke(a, "get", "a.get", key2)
			if err != nil {
				return err
			}
			missing := false
			if item1.IsUndefined() {
				c.at(fn, 688, 39)
				has, err := c.invokeBool(a, "has", "a.has", key2)
				if err != nil {
					return err
				}
				missing = !has
			}
			if !missing {
				c.at(fn, 689, 12)
				eq, err := c.innerDeepEqual(item1, item2, mode, m)
				if err != nil || eq {
					return err
				}
			}
			if mode != kLoose {
				done = true
				return js.BreakLoop
			}
			c.at(fn, 694, 14)
			might, err := c.mapMightHaveLoosePrim(a, b, key2, item2, m)
			if err != nil {
				return err
			}
			if !might {
				done = true
				return js.BreakLoop
			}
			if set == nil {
				set = &safeSet{r: c.r}
			}
			return set.add(key2)
		})
		if err != nil || done {
			return res, err
		}
		if set != nil {
			c.at(fn, 705, 12)
			return c.mapObjectEquivalence(a, b, mode, set, m)
		}
		return true, nil
	})
}

// onlyEntry is mapEquiv's comparison of b's entry key2, item2 with a's one entry.
func (c *comparisons) onlyEntry(a, key2, item2 js.Value, mode cmpMode, m *memos) (bool, error) {
	const fn = "mapEquiv"
	c.at(fn, 677, 43)
	entries, err := c.invoke(a, "entries", "a.entries")
	if err != nil {
		return false, err
	}
	c.at(fn, 677, 53)
	next, err := c.invoke(entries, "next", "a.entries(...).next")
	if err != nil {
		return false, err
	}
	c.at(fn, 677, 60)
	e, err := c.l.Get(next, "value")
	if err != nil {
		return false, err
	}
	key1, item1, err := c.entry(fn, 677, 22, 31, e, "a.entries(...).next(...).value")
	if err != nil {
		return false, err
	}
	c.at(fn, 678, 18)
	if eq, err := c.innerDeepEqual(key1, key2, mode, m); err != nil || !eq {
		return false, err
	}
	c.at(fn, 679, 18)
	return c.innerDeepEqual(item1, item2, mode, m)
}
