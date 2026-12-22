package crypto

import (
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node's lib/internal/crypto/hashnames.js and util.js: the names of the SHA digests in each of the
// crypto modules' contexts, and the symbols and helpers those modules share.

func init() {
	builtin.RegisterInternal("internal/crypto/hashnames", loadHashNames)
	builtin.RegisterInternal("internal/crypto/util", loadCryptoUtil)
}

// hashNameContexts are hashnames.js's context names, kContextNode (1) on.
var hashNameContexts = []string{"kContextNode", "kContextWebCrypto", "kContextJwkRsa", "kContextJwkRsaPss",
	"kContextJwkRsaOaep", "kContextJwkHmac"}

// hashNameTable is hashnames.js's kHashNames: a digest's name in each context.
var hashNameTable = []struct {
	key   string
	names [6]string
}{
	{"sha1", [6]string{"sha1", "SHA-1", "RS1", "PS1", "RSA-OAEP", "HS1"}},
	{"sha256", [6]string{"sha256", "SHA-256", "RS256", "PS256", "RSA-OAEP-256", "HS256"}},
	{"sha384", [6]string{"sha384", "SHA-384", "RS384", "PS384", "RSA-OAEP-384", "HS384"}},
	{"sha512", [6]string{"sha512", "SHA-512", "RS512", "PS512", "RSA-OAEP-512", "HS512"}},
}

// loadHashNames exports normalizeHashName(name, context = kContextNode), kHashNames[name]?.[context]
// over the ordinary objects node builds, so a name or context no entry has answers what
// Object.prototype holds under it, as node's does.
func loadHashNames(r *js.Runtime, module js.Value) error {
	table, err := r.NewObject()
	if err != nil {
		return err
	}
	entries := make([]js.Value, len(hashNameTable))
	for i, h := range hashNameTable {
		if entries[i], err = r.NewObject(); err != nil {
			return err
		}
		for c, n := range h.names {
			if err := entries[i].Set(strconv.Itoa(c+1), n); err != nil {
				return err
			}
		}
		if err := table.Set(h.key, entries[i]); err != nil {
			return err
		}
	}
	for i, h := range hashNameTable {
		for _, alias := range h.names {
			v, err := table.Get(alias)
			if err != nil {
				return err
			}
			if v.IsUndefined() {
				if err := table.Set(alias, entries[i]); err != nil {
					return err
				}
			}
		}
	}
	table = table.Keep()
	node, err := r.ToValue(1)
	if err != nil {
		return err
	}
	f, err := goutil.ScopedFunction(r, "normalizeHashName", 1, func(c js.FunctionCall) (js.Value, error) {
		e, err := table.GetKey(c.Argument(0))
		if err != nil || e.IsNullish() {
			return js.Value{}, err
		}
		ctx := c.Argument(1)
		if ctx.IsUndefined() {
			ctx = node
		}
		return e.GetKey(ctx)
	})
	if err != nil {
		return err
	}
	for i, n := range hashNameContexts {
		if err := f.Set(n, i+1); err != nil {
			return err
		}
	}
	return module.Set("exports", f)
}

// mdCache is node's evp_md_cache and alias_to_md_id_map (crypto_hash.cc): the digests fetched, by id,
// and the names each was looked up by or its provider gives it, in the order they came.
type mdCache struct {
	mds     []*digest
	aliases map[string]int32
	order   []string
}

type mdCacheKey struct{}

func mdCacheOf(r *js.Runtime) *mdCache {
	if m, ok := r.Data(mdCacheKey{}).(*mdCache); ok {
		return m
	}
	m := &mdCache{aliases: map[string]int32{}}
	r.SetData(mdCacheKey{}, m)
	return m
}

// fetch is FetchAndMaybeCacheMD: the id of the digest search names, fetched and its names cached the
// first time; -1 for none, with the fetch's error for a digest whose provider is not loaded.
func (m *mdCache) fetch(r *js.Runtime, search string) (int32, error) {
	d := lookupDigest(search)
	if d == nil {
		return -1, nil
	}
	if id, ok := m.aliases[d.ossl[0]]; ok {
		return id, nil
	}
	if _, err := fetchDigest(r, search); err != nil {
		return -1, err
	}
	id := int32(len(m.mds))
	m.mds = append(m.mds, d)
	for _, n := range d.ossl {
		m.emplace(n, id)
	}
	m.emplace(search, id)
	return id, nil
}

func (m *mdCache) emplace(name string, id int32) {
	if _, ok := m.aliases[name]; !ok {
		m.aliases[name] = id
		m.order = append(m.order, name)
	}
}

// listedHashes is the binding's getHashes: OpenSSL lists its digests sorted, and each one cached or
// fetched, and cached then (SaveSupportedHashAlgorithmsAndCacheMD), is listed.
func listedHashes(r *js.Runtime) []string {
	names := hashNames(legacyProvider(r))
	sort.Strings(names)
	m := mdCacheOf(r)
	listed := names[:0]
	for _, n := range names {
		if id, _ := m.fetch(r, n); id >= 0 {
			listed = append(listed, n)
		}
	}
	return listed
}

// cryptoUtil is lib/internal/crypto/util.js.
type cryptoUtil struct {
	r                   *js.Runtime
	f                   *goutil.Frames
	exports             js.Value
	kHandle, kKeyObject js.Value
	buffer              js.Value // Buffer
	includes, bind      js.Value // ArrayPrototypeIncludes, FunctionPrototypeBind
	promise             js.Value // Promise
	lazyDOMException    js.Value
	binding             js.Value // internalBinding('crypto')
	kKeyOps             js.Value
	onDone, executor    js.Value
	hashCache           js.Value // getHashCache's, once made

	ciphers, hashes, curves []string // getCiphers', getHashes' and getCurves' cached results
}

type cryptoUtilKey struct{}

// utilOf is r's internal/crypto/util.
func utilOf(r *js.Runtime) (*cryptoUtil, error) {
	if u, ok := r.Data(cryptoUtilKey{}).(*cryptoUtil); ok {
		return u, nil
	}
	if _, err := builtin.Require(r, "internal/crypto/util"); err != nil {
		return nil, err
	}
	if u, ok := r.Data(cryptoUtilKey{}).(*cryptoUtil); ok {
		return u, nil
	}
	return nil, r.ThrowTypeError("internal/crypto/util did not load")
}

func loadCryptoUtil(r *js.Runtime, module js.Value) error {
	u := &cryptoUtil{r: r, f: goutil.NewFrames(r, "node:internal/crypto/util")}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&u.kHandle, "kHandle"}, {&u.kKeyObject, "kKeyObject"}} {
		v, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = v.Keep()
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&u.includes, "ArrayPrototypeIncludes"}, {&u.bind, "FunctionPrototypeBind"}, {&u.promise, "Promise"}} {
		v, err := prim.Get(p.name)
		if err != nil {
			return err
		}
		*p.dst = v.Keep()
	}
	if u.binding, err = builtin.Binding(r, "crypto"); err != nil {
		return err
	}
	u.binding = u.binding.Keep()
	buf, err := builtin.Require(r, "buffer")
	if err != nil {
		return err
	}
	if u.buffer, err = buf.Get("Buffer"); err != nil {
		return err
	}
	u.buffer = u.buffer.Keep()
	iu, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if u.lazyDOMException, err = iu.Get("lazyDOMException"); err != nil {
		return err
	}
	u.lazyDOMException = u.lazyDOMException.Keep()
	if u.kKeyOps, err = r.NewObject(); err != nil {
		return err
	}
	for i, op := range []string{"sign", "verify", "encrypt", "decrypt", "wrapKey", "unwrapKey", "deriveKey", "deriveBits"} {
		if err := u.kKeyOps.Set(op, i+1); err != nil {
			return err
		}
	}
	u.kKeyOps = u.kKeyOps.Keep()
	if u.onDone, err = goutil.ScopedFunction(r, "onDone", 4, u.onDoneCall); err != nil {
		return err
	}
	u.onDone = u.onDone.Keep()
	if u.executor, err = r.NewScopedMethod("", 3, u.jobExecutor); err != nil {
		return err
	}
	u.executor = u.executor.Keep()
	normalizeHashName, err := builtin.Require(r, "internal/crypto/hashnames")
	if err != nil {
		return err
	}
	aliases, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, c := range []string{"P-256", "P-384", "P-521"} {
		if err := aliases.Set(c, namedCurveAliases[c]); err != nil {
			return err
		}
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	fn := func(name string, length int, f js.Func) (js.Value, error) {
		return goutil.ScopedFunction(r, name, length, f)
	}
	list := func(cached *[]string, names func() []string) (js.Value, error) {
		return r.NewScopedMethod("", 0, func(js.FunctionCall) (js.Value, error) {
			if *cached == nil {
				*cached = append([]string{}, filterDuplicateStrings(names())...)
			}
			return r.ToValue(append([]string{}, *cached...))
		})
	}
	secLevel, err := u.binding.Get("getOpenSSLSecLevelCrypto")
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		make func() (js.Value, error)
	}{
		{"getArrayBufferOrView", func() (js.Value, error) {
			return u.hidden(3, func(c js.FunctionCall) (js.Value, error) {
				return u.arrayBufferOrView(c.Argument(0), c.Argument(1).String(), c.Argument(2))
			})
		}},
		{"getCiphers", func() (js.Value, error) { return list(&u.ciphers, func() []string { return guardedCipherNames(r) }) }},
		{"getCurves", func() (js.Value, error) { return list(&u.curves, builtinCurveNames) }},
		{"getDataViewOrTypedArrayBuffer", func() (js.Value, error) {
			return fn("getDataViewOrTypedArrayBuffer", 1, u.viewBuffer)
		}},
		{"getHashes", func() (js.Value, error) { return list(&u.hashes, func() []string { return listedHashes(r) }) }},
		{"kHandle", func() (js.Value, error) { return u.kHandle, nil }},
		{"kKeyObject", func() (js.Value, error) { return u.kKeyObject, nil }},
		{"setEngine", func() (js.Value, error) { return fn("setEngine", 2, u.setEngine) }},
		{"toBuf", func() (js.Value, error) { return fn("toBuf", 2, u.toBufCall) }},
		{"kNamedCurveAliases", func() (js.Value, error) { return aliases, nil }},
		{"normalizeAlgorithm", func() (js.Value, error) { return fn("normalizeAlgorithm", 2, u.normalizeAlgorithm) }},
		{"normalizeHashName", func() (js.Value, error) { return normalizeHashName, nil }},
		{"hasAnyNotIn", func() (js.Value, error) { return fn("hasAnyNotIn", 2, u.hasAnyNotIn) }},
		{"validateByteSource", func() (js.Value, error) { return u.hidden(2, u.validateByteSource) }},
		{"validateKeyOps", func() (js.Value, error) { return fn("validateKeyOps", 2, u.validateKeyOps) }},
		{"jobPromise", func() (js.Value, error) { return fn("jobPromise", 1, u.jobPromise) }},
		{"validateMaxBufferLength", func() (js.Value, error) {
			return fn("validateMaxBufferLength", 2, u.validateMaxBufferLength)
		}},
		{"bigIntArrayToUnsignedBigInt", func() (js.Value, error) {
			return fn("bigIntArrayToUnsignedBigInt", 1, u.bigIntArrayToUnsignedBigInt)
		}},
		{"bigIntArrayToUnsignedInt", func() (js.Value, error) {
			return fn("bigIntArrayToUnsignedInt", 1, u.bigIntArrayToUnsignedInt)
		}},
		{"getBlockSize", func() (js.Value, error) {
			return fn("getBlockSize", 1, u.shaSize(map[string]int{"SHA-1": 512, "SHA-256": 512, "SHA-384": 1024, "SHA-512": 1024}))
		}},
		{"getDigestSizeInBytes", func() (js.Value, error) {
			return fn("getDigestSizeInBytes", 1, u.shaSize(map[string]int{"SHA-1": 20, "SHA-256": 32, "SHA-384": 48, "SHA-512": 64}))
		}},
		{"getStringOption", func() (js.Value, error) { return fn("getStringOption", 2, u.getStringOption) }},
		{"getUsagesUnion", func() (js.Value, error) { return fn("getUsagesUnion", 1, u.getUsagesUnion) }},
		{"secureHeapUsed", func() (js.Value, error) { return fn("secureHeapUsed", 0, u.secureHeapUsed) }},
		{"getCachedHashId", func() (js.Value, error) {
			return fn("getCachedHashId", 1, func(c js.FunctionCall) (js.Value, error) {
				id, err := u.cachedHashID(c.Argument(0))
				if err != nil {
					return js.Value{}, err
				}
				return r.ToValue(id)
			})
		}},
		{"getHashCache", func() (js.Value, error) {
			return fn("getHashCache", 0, func(js.FunctionCall) (js.Value, error) { return u.getHashCache() })
		}},
		{"getOpenSSLSecLevel", func() (js.Value, error) { return secLevel, nil }},
	} {
		v, err := e.make()
		if err != nil {
			return err
		}
		if err := exports.Set(e.name, v); err != nil {
			return err
		}
	}
	u.exports = exports.Keep()
	r.SetData(cryptoUtilKey{}, u)
	return module.Set("exports", exports)
}

// filterDuplicateStrings is internal/util's: the names, sorted, one per name ignoring case (the last).
func filterDuplicateStrings(items []string) []string {
	byKey := map[string]string{}
	var keys []string
	for _, it := range items {
		k := strings.ToLower(it)
		if _, ok := byKey[k]; !ok {
			keys = append(keys, k)
		}
		byKey[k] = it
	}
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = byKey[k]
	}
	sort.Strings(out)
	return out
}

// hidden is hideStackFrames(fn), the function node's lib makes of an arrow it wraps: wrappedFn,
// whose errors start at its caller, and whose withoutStackTrace is the arrow (of length).
func (u *cryptoUtil) hidden(length int, f js.Func) (js.Value, error) {
	inner, err := u.r.NewScopedMethod("", length, f)
	if err != nil {
		return js.Value{}, err
	}
	w, err := goutil.ScopedFunction(u.r, "wrappedFn", 0, f)
	if err != nil {
		return js.Value{}, err
	}
	return w, w.Set("withoutStackTrace", inner)
}

// newDOMException is lazyDOMException(msg, name), or (msg, { name, cause }) when cause is given: a
// DOMException whose stack starts at the frame running.
func (u *cryptoUtil) newDOMException(msg, name string, cause js.Value) (js.Value, error) {
	arg := u.str(name)
	if cause.Runtime() != nil {
		var err error
		if arg, err = u.r.NewObject(); err != nil {
			return js.Value{}, err
		}
		if err := arg.Set("name", name); err != nil {
			return js.Value{}, err
		}
		if err := arg.Set("cause", cause); err != nil {
			return js.Value{}, err
		}
	}
	return u.r.Call(u.lazyDOMException, js.Value{}, u.str(msg), arg)
}

// domException throws newDOMException's.
func (u *cryptoUtil) domException(msg, name string, cause js.Value) error {
	e, err := u.newDOMException(msg, name, cause)
	if err != nil {
		return err
	}
	return u.r.Throw(e)
}

func (u *cryptoUtil) isAnyArrayBuffer(v js.Value) bool {
	return u.r.InternalClass(v) == "ArrayBuffer" || u.r.IsSharedArrayBuffer(v)
}

// str is s as a JS string.
func (u *cryptoUtil) str(s string) js.Value {
	v, err := u.r.ToValue(s)
	if err != nil {
		return js.Value{}
	}
	return v
}

// toBuf is toBuf(val, encoding): a string as a Buffer (encoding 'buffer' being UTF-8), else val.
func (u *cryptoUtil) toBuf(v, encoding js.Value) (js.Value, error) {
	if !v.IsString() {
		return v, nil
	}
	if encoding.EqualsString("buffer") {
		encoding = u.str("utf8")
	}
	from, err := u.buffer.Get("from")
	if err != nil {
		return js.Value{}, err
	}
	return from.Call(u.buffer, v, encoding)
}

func (u *cryptoUtil) toBufCall(c js.FunctionCall) (js.Value, error) {
	if !c.Argument(0).IsString() {
		return c.Argument(0), nil
	}
	var out js.Value
	err := u.f.Method("toBuf", 95, 19, c.This, js.Value{}, func() error {
		var err error
		out, err = u.toBuf(c.Argument(0), c.Argument(1))
		return err
	})
	return out, err
}

// arrayBufferOrView is getArrayBufferOrView(buffer, name, encoding).
func (u *cryptoUtil) arrayBufferOrView(buf js.Value, name string, encoding js.Value) (js.Value, error) {
	if u.isAnyArrayBuffer(buf) {
		return buf, nil
	}
	if buf.IsString() {
		return u.toBuf(buf, encoding)
	}
	if !buf.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(u.r, name, bufferSourceTypes, buf)
	}
	return buf, nil
}

func (u *cryptoUtil) validateByteSource(c js.FunctionCall) (js.Value, error) {
	v, err := u.toBuf(c.Argument(0), js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if u.isAnyArrayBuffer(v) || v.IsArrayBufferView() {
		return v, nil
	}
	return js.Value{}, errors.ArgType(u.r, c.Argument(1).String(),
		[]string{"string", "ArrayBuffer", "TypedArray", "DataView", "Buffer"}, v)
}

// viewBuffer is getDataViewOrTypedArrayBuffer(V): the buffer of a view, as the primordial getters
// read it (so they throw for anything else).
func (u *cryptoUtil) viewBuffer(c js.FunctionCall) (js.Value, error) {
	v := c.Argument(0)
	if b, ok := u.r.ViewBuffer(v); ok {
		return b, nil
	}
	prim, err := builtin.Primordials(u.r)
	if err != nil {
		return js.Value{}, err
	}
	get, err := prim.Get("TypedArrayPrototypeGetBuffer")
	if err != nil {
		return js.Value{}, err
	}
	return u.r.Call(get, js.Value{}, v)
}

func (u *cryptoUtil) setEngine(c js.FunctionCall) (js.Value, error) {
	id, flags := c.Argument(0), c.Argument(1)
	return js.Value{}, u.f.Method("setEngine", 122, 3, c.This, js.Value{}, func() error {
		if err := errors.ValidateString(u.r, id, "id"); err != nil {
			return err
		}
		if flags.ToBoolean() {
			u.f.At("setEngine", 124, 5)
			if err := errors.ValidateNumber(u.r, flags, "flags", nil, nil); err != nil {
				return err
			}
		}
		// warp's OpenSSL is Go's crypto: it has no engines, as a node built with OPENSSL_NO_ENGINE.
		u.f.At("setEngine", 132, 11)
		return errors.Coded(u.r, "Error", "ERR_CRYPTO_CUSTOM_ENGINE_NOT_SUPPORTED", "Custom engines not supported by this OpenSSL")
	})
}

func (u *cryptoUtil) normalizeAlgorithm(c js.FunctionCall) (js.Value, error) {
	w, err := getWebCrypto(u.r)
	if err != nil {
		return js.Value{}, err
	}
	return w.normalizeJS(c.Argument(0), c.Argument(1), c.This)
}

func (u *cryptoUtil) hasAnyNotIn(c js.FunctionCall) (js.Value, error) {
	set, checks := c.Argument(0), c.Argument(1)
	found := false
	err := u.f.Method("hasAnyNotIn", 411, 19, c.This, js.Value{}, func() error {
		return u.r.ForOfNamed(set, "set", func(s js.Value) error {
			in, err := u.r.Call(u.includes, js.Value{}, checks, s)
			if err != nil || in.ToBoolean() {
				return err
			}
			found = true
			return js.BreakLoop
		})
	})
	return u.r.Bool(found), err
}

func (u *cryptoUtil) validateKeyOps(c js.FunctionCall) (js.Value, error) {
	keyOps, usages := c.Argument(0), c.Argument(1)
	if keyOps.IsUndefined() {
		return js.Value{}, nil
	}
	return js.Value{}, u.f.Method("validateKeyOps", 538, 3, c.This, js.Value{}, func() error {
		r := u.r
		if err := errors.ValidateArray(r, keyOps, "keyData.key_ops", 0); err != nil {
			return err
		}
		var flags int32
		for n := 0; ; n++ {
			l, err := keyOps.Get("length")
			if err != nil {
				return err
			}
			if ln, err := l.ToNumber(); err != nil || float64(n) >= ln {
				if err != nil {
					return err
				}
				break
			}
			op, err := keyOps.Get(strconv.Itoa(n))
			if err != nil {
				return err
			}
			flag, err := u.kKeyOps.GetKey(op)
			if err != nil {
				return err
			}
			if flag.IsUndefined() {
				continue
			}
			f, err := flag.ToInt32()
			if err != nil {
				return err
			}
			bit := int32(1) << (uint32(f) & 31)
			if flags&bit != 0 {
				u.f.At("validateKeyOps", 548, 13)
				return u.domException("Duplicate key operation", "DataError", js.Value{})
			}
			flags |= bit
		}
		if usages.IsUndefined() {
			return nil
		}
		u.f.At("validateKeyOps", 557, 23)
		return r.ForOfNamed(usages, "usagesSet", func(use js.Value) error {
			in, err := r.Call(u.includes, js.Value{}, keyOps, use)
			if err != nil || in.ToBoolean() {
				return err
			}
			u.f.At("validateKeyOps", 559, 15)
			return u.domException("Key operations and usage mismatch", "DataError", js.Value{})
		})
	})
}

// jobPromise is jobPromise(getJob): a promise of what the job getJob makes gives its ondone, run.
func (u *cryptoUtil) jobPromise(c js.FunctionCall) (js.Value, error) {
	var p js.Value
	err := u.f.Method("jobPromise", 445, 10, c.This, js.Value{}, func() error {
		exec, err := u.r.Bind(u.executor, 2, c.Argument(0))
		if err != nil {
			return err
		}
		p, err = u.r.New(u.promise, exec)
		return err
	})
	return p, err
}

// jobExecutor is jobPromise's executor, (resolve, reject) bound to getJob.
func (u *cryptoUtil) jobExecutor(c js.FunctionCall) (js.Value, error) {
	r := u.r
	getJob, resolve, reject := c.Argument(0), c.Argument(1), c.Argument(2)
	err := u.f.In("", 447, 19, func() error {
		if !getJob.IsFunction() {
			return r.ThrowTypeError("getJob is not a function")
		}
		job, err := r.Call(getJob, js.Value{})
		if err != nil {
			return err
		}
		u.f.At("", 448, 18)
		ondone, err := r.Call(u.bind, js.Value{}, u.onDone, job, resolve, reject)
		if err != nil {
			return err
		}
		if err := goutil.Set(r, job, u.str("ondone"), ondone); err != nil {
			return err
		}
		u.f.At("", 449, 11)
		run, err := goutil.Get(r, job, u.str("run"))
		if err != nil {
			return err
		}
		if !run.IsFunction() {
			return r.ThrowTypeError("job.run is not a function")
		}
		_, err = r.Call(run, job)
		return err
	})
	thrown, ok := goutil.Thrown(err)
	if !ok {
		return js.Value{}, err
	}
	return js.Value{}, u.f.In("", 451, 7, func() error { return u.done(js.Value{}, resolve, reject, thrown, js.Value{}) })
}

func (u *cryptoUtil) onDoneCall(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, u.done(c.This, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
}

// done is onDone(resolve, reject, err, result), called on this.
func (u *cryptoUtil) done(this, resolve, reject, e, result js.Value) error {
	if !e.ToBoolean() {
		_, err := u.r.Call(resolve, js.Value{}, result)
		return err
	}
	return u.f.Method("onDone", 437, 19, this, js.Value{}, func() error {
		ex, err := u.newDOMException("The operation failed for an operation-specific reason", "OperationError", e)
		if err != nil {
			return err
		}
		_, err = u.r.Call(reject, js.Value{}, ex)
		return err
	})
}

func (u *cryptoUtil) validateMaxBufferLength(c js.FunctionCall) (js.Value, error) {
	data, name := c.Argument(0), c.Argument(1)
	return js.Value{}, u.f.Method("validateMaxBufferLength", 308, 12, c.This, js.Value{}, func() error {
		l, err := goutil.Get(u.r, data, u.str("byteLength"))
		if err != nil {
			return err
		}
		over := false
		if l.IsBigInt() {
			over = l.ToBigInt().Cmp(big.NewInt(kMaxBufferLength)) > 0
		} else {
			n, err := l.ToNumber()
			if err != nil {
				return err
			}
			over = n > kMaxBufferLength
		}
		if !over {
			return nil
		}
		u.f.At("validateMaxBufferLength", 309, 11)
		return u.domException(name.String()+" must be less than "+strconv.Itoa(kMaxBufferLength+1)+" bits", "OperationError", js.Value{})
	})
}

// arrayLength is input.length, as a loop over input reads it.
func (u *cryptoUtil) arrayLength(v js.Value) (int, error) {
	l, err := goutil.Get(u.r, v, u.str("length"))
	if err != nil {
		return 0, err
	}
	n, err := l.ToNumber()
	if err != nil || math.IsNaN(n) || n <= 0 {
		return 0, err
	}
	return int(math.Min(n, math.MaxInt32)), nil
}

// bigIntArrayToUnsignedInt reads a big-endian unsigned integer of up to 32 bits (as an int32, which
// may be negative), undefined when it has more.
func (u *cryptoUtil) bigIntArrayToUnsignedInt(c js.FunctionCall) (js.Value, error) {
	input := c.Argument(0)
	n, err := u.arrayLength(input)
	if err != nil {
		return js.Value{}, err
	}
	var result int32
	for i := 0; i < n; i++ {
		reversed := n - i - 1
		x, err := input.Get(strconv.Itoa(i))
		if err != nil {
			return js.Value{}, err
		}
		if reversed >= 4 && x.ToBoolean() {
			return js.Value{}, nil
		}
		if x.IsBigInt() {
			return js.Value{}, u.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		}
		b, err := x.ToInt32()
		if err != nil {
			return js.Value{}, err
		}
		result |= b << (uint32(8*reversed) & 31)
	}
	return u.r.ToValue(result)
}

func (u *cryptoUtil) bigIntArrayToUnsignedBigInt(c js.FunctionCall) (js.Value, error) {
	input := c.Argument(0)
	n, err := u.arrayLength(input)
	if err != nil {
		return js.Value{}, err
	}
	prim, err := builtin.Primordials(u.r)
	if err != nil {
		return js.Value{}, err
	}
	bigInt, err := prim.Get("BigInt")
	if err != nil {
		return js.Value{}, err
	}
	result := new(big.Int)
	for i := 0; i < n; i++ {
		x, err := input.Get(strconv.Itoa(i))
		if err != nil {
			return js.Value{}, err
		}
		b, err := u.r.Call(bigInt, js.Value{}, x)
		if err != nil {
			return js.Value{}, err
		}
		result.Or(result, new(big.Int).Lsh(b.ToBigInt(), uint(8*(n-i-1))))
	}
	return u.r.NewBigInt(result)
}

// shaSize is getBlockSize or getDigestSizeInBytes: the size of a SHA digest by its Web Crypto name.
func (u *cryptoUtil) shaSize(sizes map[string]int) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		name := c.Argument(0)
		if !name.IsString() {
			return js.Value{}, nil
		}
		s, ok := sizes[name.String()]
		if !ok {
			return js.Value{}, nil
		}
		return u.r.ToValue(s)
	}
}

func (u *cryptoUtil) getStringOption(c js.FunctionCall) (js.Value, error) {
	options, key := c.Argument(0), c.Argument(1)
	if !options.ToBoolean() {
		return js.Value{}, nil
	}
	v, err := options.GetKey(key)
	if err != nil || v.IsNullish() {
		return v, err
	}
	return v, u.f.Method("getStringOption", 490, 5, c.This, js.Value{}, func() error {
		return errors.ValidateString(u.r, v, "options."+key.String())
	})
}

func (u *cryptoUtil) getUsagesUnion(c js.FunctionCall) (js.Value, error) {
	set := c.Argument(0)
	var out []js.Value
	for _, usage := range c.Arguments[min(1, len(c.Arguments)):] {
		has, err := goutil.Get(u.r, set, u.str("has"))
		if err != nil {
			return js.Value{}, err
		}
		if !has.IsFunction() {
			return js.Value{}, u.r.ThrowTypeError("usageSet.has is not a function")
		}
		in, err := u.r.Call(has, set, usage)
		if err != nil {
			return js.Value{}, err
		}
		if in.ToBoolean() {
			out = append(out, usage)
		}
	}
	return u.r.NewArray(out...)
}

func (u *cryptoUtil) secureHeapUsed(js.FunctionCall) (js.Value, error) {
	option := func(name string) (float64, error) {
		v, err := builtin.OptionJS(u.r, name)
		if err != nil {
			return 0, err
		}
		return v.ToNumber()
	}
	total, err := option("--secure-heap")
	if err != nil {
		return js.Value{}, err
	}
	least, err := option("--secure-heap-min")
	if err != nil {
		return js.Value{}, err
	}
	used := 0.0 // Go's crypto keeps no secure heap: none of it is ever used.
	o, err := u.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v float64
	}{{"total", total}, {"used", used}, {"utilization", used / total}, {"min", least}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// getHashCache is the object of the digest ids by name the Hash constructor and hash() pass the
// binding, which records there each name it looks up: the binding's aliases when first asked for.
func (u *cryptoUtil) getHashCache() (js.Value, error) {
	if u.hashCache.Runtime() != nil {
		return u.hashCache, nil
	}
	c, err := cachedAliases(u.r)
	if err != nil {
		return js.Value{}, err
	}
	u.hashCache = c.Keep()
	return u.hashCache, nil
}

// cachedAliases is the binding's getCachedAliases: a null-prototype object of the cached names' ids.
func cachedAliases(r *js.Runtime) (js.Value, error) {
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObjectWithPrototype(null)
	if err != nil {
		return js.Value{}, err
	}
	m := mdCacheOf(r)
	for _, n := range m.order {
		if err := o.Set(n, uint32(m.aliases[n])); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// cachedHashID is getCachedHashId(algorithm): its id in the hash cache, or -1.
func (u *cryptoUtil) cachedHashID(algorithm js.Value) (int32, error) {
	c, err := u.getHashCache()
	if err != nil {
		return -1, err
	}
	v, err := c.GetKey(algorithm)
	if err != nil || v.IsUndefined() {
		return -1, err
	}
	n, err := v.ToInt32()
	return n, err
}

// digestImplementation is the binding's GetDigestImplementation(algorithm, id, cache), as the Hash
// constructor and hash() call it with getCachedHashId(algorithm) and getHashCache(): the digest
// cached under id, or else the one algorithm names, fetched and cached, its id then recorded under
// algorithm in cache too; nil for none, with errFetch for a digest whose provider is not loaded.
func digestImplementation(r *js.Runtime, algorithm js.Value, id int32, cache js.Value) (*digest, error) {
	m := mdCacheOf(r)
	if id >= 0 && int(id) < len(m.mds) {
		return m.mds[id], nil
	}
	id, err := m.fetch(r, algorithm.String())
	if id < 0 {
		return nil, err
	}
	name := algorithm.String()
	m.emplace(name, id)
	v, err := r.ToValue(id)
	if err != nil {
		return nil, err
	}
	return m.mds[id], cache.SetKey(algorithm, v)
}

// digest is digestImplementation(algorithm, getCachedHashId(algorithm), getHashCache()).
func (u *cryptoUtil) digest(algorithm js.Value) (*digest, error) {
	id, err := u.cachedHashID(algorithm)
	if err != nil {
		return nil, err
	}
	return digestImplementation(u.r, algorithm, id, u.hashCache)
}
